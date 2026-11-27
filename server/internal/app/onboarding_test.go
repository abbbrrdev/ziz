package app

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/onboarding"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/usage"
)

func newOnboardingTestApp(t *testing.T, cfg *config.Config) (*app, router, *fakeChannel) {
	t.Helper()
	if cfg.Location == nil {
		cfg.Location = time.UTC
	}
	if cfg.AllowedHandles == nil {
		cfg.AllowedHandles = map[string]bool{}
	}
	if cfg.Operators == nil {
		cfg.Operators = map[string]string{}
	}
	if cfg.PrivacyURL == "" {
		cfg.PrivacyURL = "https://ziz.example/privacy"
	}
	if cfg.PrivacyVersion == "" {
		cfg.PrivacyVersion = "v1"
	}
	ob, err := onboarding.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	channel := &fakeChannel{}
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: cfg, log: slog.New(slog.NewTextHandler(io.Discard, nil)), onboarding: ob, actions: actions, store: st,
		clock: func() time.Time { return time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC) }}
	return a, router{plugins: []Channel{channel}}, channel
}

func TestOnboardingAccessModesAndInviteCodes(t *testing.T) {
	ctx := context.Background()
	t.Run("allowlist migrates existing user without welcome", func(t *testing.T) {
		a, r, channel := newOnboardingTestApp(t, &config.Config{Access: "allowlist", AllowedHandles: map[string]bool{"@old": true}})
		d := &dispatcher{ctx: ctx, a: a}
		if !a.allowed(d, r, "wa:old", "привет", []string{"@old"}) {
			t.Fatal("allowlisted user rejected")
		}
		user, ok := a.onboarding.User("wa:old")
		if !ok || user.Source != onboarding.SourceLegacy || len(channel.sent) != 0 {
			t.Fatalf("legacy=%#v messages=%v", user, channel.sent)
		}
		if a.allowIncoming(ctx, r, "wa:stranger", "привет", nil).allowed {
			t.Fatal("stranger admitted in allowlist mode")
		}
	})

	t.Run("invite admits once and rejects a spent code", func(t *testing.T) {
		a, r, _ := newOnboardingTestApp(t, &config.Config{Access: "invite"})
		codes, err := a.onboarding.CreateInvites("wa:operator", 1, a.now())
		if err != nil {
			t.Fatal(err)
		}
		got := a.allowIncoming(ctx, r, "wa:one", "/start "+codes[0].Code, nil)
		if !got.allowed || !got.fresh {
			t.Fatalf("invite admission = %#v", got)
		}
		if a.allowIncoming(ctx, r, "wa:two", codes[0].Code, nil).allowed {
			t.Fatal("spent invite admitted another user")
		}
		if a.allowIncoming(ctx, r, "wa:three", "z0000000000000000", nil).allowed {
			t.Fatal("invalid invite admitted user")
		}
	})

	t.Run("open caps new users per day", func(t *testing.T) {
		a, r, _ := newOnboardingTestApp(t, &config.Config{Access: "open", NewUsersPerDay: 1})
		if got := a.allowIncoming(ctx, r, "wa:one", "привет", nil); !got.allowed || !got.fresh {
			t.Fatalf("first open user = %#v", got)
		}
		if got := a.allowIncoming(ctx, r, "wa:two", "привет", nil); got.allowed {
			t.Fatalf("daily cap ignored: %#v", got)
		}
		if got := a.allowIncoming(ctx, r, "wa:one", "ещё", nil); !got.allowed || got.fresh {
			t.Fatalf("known open user lost admission: %#v", got)
		}
	})
}

func TestOnboardingWelcomeAndPrivacyVersion(t *testing.T) {
	a, r, channel := newOnboardingTestApp(t, &config.Config{Access: "open", NewUsersPerDay: 3, PrivacyVersion: "v1"})
	result := a.allowIncoming(context.Background(), r, "wa:new", "привет", nil)
	if !result.fresh {
		t.Fatal("new user was not marked fresh")
	}
	a.showOnboarding(context.Background(), r, "wa:new")
	if len(channel.sent) != 2 || !strings.Contains(channel.sent[0], "Я храню наш чат") || !strings.Contains(channel.sent[0], "позвони в ресторан") {
		t.Fatalf("welcome messages = %v", channel.sent)
	}
	if a.maybeShowPrivacyUpdate(context.Background(), r, "wa:new") {
		t.Fatal("same privacy version should not send an update")
	}
	a.cfg.PrivacyVersion = "v2"
	if !a.maybeShowPrivacyUpdate(context.Background(), r, "wa:new") {
		t.Fatal("changed privacy version did not send an update")
	}
	if a.maybeShowPrivacyUpdate(context.Background(), r, "wa:new") {
		t.Fatal("privacy update was repeated")
	}
	user, _ := a.onboarding.User("wa:new")
	if user.PrivacyVersion != "v2" || user.PrivacyConsentAt.IsZero() {
		t.Fatalf("privacy consent = %#v", user)
	}
}

func TestWaitlistCommandsApproveAndTrackNewUserSource(t *testing.T) {
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	a, r, channel := newOnboardingTestApp(t, &config.Config{Access: "invite", Operators: map[string]string{"wa:operator": "Оператор"}})
	recorder, err := usage.Open(t.TempDir(), usage.Options{SecretKey: make([]byte, 32), Enabled: true, Location: time.UTC, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	a.usage = recorder
	if !a.handleOnboardingText(context.Background(), r, "wa:person", "хочу в лист ожидания", "Аня") {
		t.Fatal("waitlist request was not handled")
	}
	if !a.handleOnboardingOperator(context.Background(), r, "wa:operator", "wa:operator", "/waitlist") {
		t.Fatal("waitlist command was not handled")
	}
	if !a.handleOnboardingOperator(context.Background(), r, "wa:operator", "wa:operator", "/approve 1") {
		t.Fatal("approve command was not handled")
	}
	user, ok := a.onboarding.User("wa:person")
	if !ok || user.Source != onboarding.SourceWaitlist {
		t.Fatalf("approved user = %#v", user)
	}
	if events, err := recorder.EventsForUser("wa:person"); err != nil || len(events) != 1 || events[0].NewUserSource != onboarding.SourceWaitlist {
		t.Fatalf("usage events = %#v err=%v", events, err)
	}
	joined := strings.Join(channel.sent, "\n")
	if !strings.Contains(joined, "Ты в Ziz!") || !strings.Contains(joined, "В листе ожидания: 1") {
		t.Fatalf("operator and admission messages = %v", channel.sent)
	}
}

// TestOnboardingEndToEndInEnglishAndKazakh drives the whole first-contact
// flow — automatic language detection (two messages in a row, per
// docs/tasks/52-i18n.md §3), admission, the welcome message, and the
// "давай"-button reply — for an English and a Kazakh person, checking at
// every step that the catalog's translation (not the Russian default) went
// out.
func TestOnboardingEndToEndInEnglishAndKazakh(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		lang   string
		sample string
	}{
		{"en", "Hi there, I need some help with a booking today"},
		{"kk", "Сәлеметсіз бе, маған көмек керек еді"},
	}
	for _, tc := range cases {
		t.Run(tc.lang, func(t *testing.T) {
			a, r, channel := newOnboardingTestApp(t, &config.Config{Access: "open", NewUsersPerDay: 3, PrivacyVersion: "v1"})
			handle := "wa:" + tc.lang + "-user"

			a.detectLang(handle, tc.sample)
			a.detectLang(handle, tc.sample)
			if got := a.userLang(handle); got != tc.lang {
				t.Fatalf("detected lang = %q, want %q", got, tc.lang)
			}

			result := a.allowIncoming(ctx, r, handle, tc.sample, nil)
			if !result.allowed || !result.fresh {
				t.Fatalf("allowIncoming = %#v", result)
			}

			a.showOnboarding(ctx, r, handle)
			if len(channel.sent) == 0 {
				t.Fatal("no welcome message sent")
			}
			wantWelcome := handle + "|" + i18n.T(tc.lang, "onboarding.welcome", a.cfg.PrivacyURL)
			if channel.sent[0] != wantWelcome {
				t.Fatalf("welcome = %q, want %q", channel.sent[0], wantWelcome)
			}

			if !a.handleOnboardingText(ctx, r, handle, "onboarding_start", "") {
				t.Fatal("onboarding_start was not handled")
			}
			wantStart := handle + "|" + i18n.T(tc.lang, "onboarding.lets_go")
			if last := channel.sent[len(channel.sent)-1]; last != wantStart {
				t.Fatalf("start reply = %q, want %q", last, wantStart)
			}
		})
	}
}
