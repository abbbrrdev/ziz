package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/weather"
)

// TestSyncTaskStatusWidgetSendsThenEditsSameMessage is the task-14 test the
// spec calls for explicitly: a status Widget updates on a task event instead
// of a brand new message each time.
func TestSyncTaskStatusWidgetSendsThenEditsSameMessage(t *testing.T) {
	var sends, edits int
	var lastEditChatData string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/sendWidget"):
			sends++
			w.Write([]byte(`{"ok":true,"result":{"message_id":77}}`))
		case strings.HasSuffix(r.URL.Path, "/editMessageWidgetData"):
			edits++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			lastEditChatData, _ = body["chat_data"].(string)
			w.Write([]byte(`{"ok":true,"result":{}}`))
		default:
			w.Write([]byte(`{"ok":true,"result":{}}`))
		}
	}))
	defer srv.Close()
	tg := telegram.New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	tg.BaseURL = srv.URL

	tasks, err := task.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	tk, err := tasks.Create("tg:42", "Столик в Хинкальной", []task.Step{
		{Text: "Написал ресторану", Done: true},
		{Text: "Ждём ответа"},
	}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	a := &app{cfg: &config.Config{TGWidgets: true}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), tasks: tasks, actions: &action.Store{}}
	r := router{tg: tg}

	a.syncTaskStatusWidget(context.Background(), r, tk)
	if sends != 1 || edits != 0 {
		t.Fatalf("first sync: sends=%d edits=%d", sends, edits)
	}

	tk, err = tasks.Update(tk.ID, func(t *task.Task) { t.Plan[1].Done = true })
	if err != nil {
		t.Fatal(err)
	}
	a.syncTaskStatusWidget(context.Background(), r, tk)
	if sends != 1 || edits != 1 {
		t.Fatalf("second sync: sends=%d edits=%d", sends, edits)
	}
	if !strings.Contains(lastEditChatData, `"s":"done"`) {
		t.Fatalf("edit payload = %s", lastEditChatData)
	}
}

func TestSyncTaskStatusWidgetNoopsWhenDisabled(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}))
	defer srv.Close()
	tg := telegram.New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	tg.BaseURL = srv.URL

	tasks, err := task.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	tk, err := tasks.Create("tg:42", "Столик", []task.Step{{Text: "шаг"}}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &config.Config{TGWidgets: false}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), tasks: tasks, actions: &action.Store{}}
	a.syncTaskStatusWidget(context.Background(), router{tg: tg}, tk)
	if calls != 0 {
		t.Fatalf("ZIZ_TG_WIDGETS=off must never call Telegram, got %d calls", calls)
	}
}

// TestSendBriefingWidget checks the morning briefing sends a Widget right
// after its text, built straight from the facts (no model call).
func TestSendBriefingWidget(t *testing.T) {
	var sawWidget bool
	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendWidget") {
			sawWidget = true
			w.Write([]byte(`{"ok":true,"result":{"message_id":5}}`))
			return
		}
		w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer tgSrv.Close()
	tg := telegram.New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	tg.BaseURL = tgSrv.URL

	wSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/forecast":
			w.Write([]byte(`{"daily":{"temperature_2m_max":[6.9],"temperature_2m_min":[-2.3],"precipitation_sum":[0.0],"windspeed_10m_max":[15.6]}}`))
		case "/air-quality":
			w.Write([]byte(`{"current":{"pm2_5":7.3,"european_aqi":25}}`))
		}
	}))
	defer wSrv.Close()
	wc := &weather.Client{HTTP: wSrv.Client(), ForecastURL: wSrv.URL + "/forecast", AirQualityURL: wSrv.URL + "/air-quality"}

	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ag := agent.New(&stubLLM{text: "x"}, kino.New(), wc, rates.New(), st, loc, 1, log, nil)
	if err := st.SetCity("tg:42", 1); err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &config.Config{TGWidgets: true}, log: log, agent: ag, actions: &action.Store{}}

	if err := a.sendBriefingWidget(context.Background(), router{tg: tg}, "tg:42"); err != nil {
		t.Fatal(err)
	}
	if !sawWidget {
		t.Fatal("briefing widget was never sent")
	}
}

// TestBriefingSenderSendsExactlyOneMessage is the regression test for the
// briefing going out twice (text card from the model + widget from facts):
// with widgets on, only the widget call happens (sendWidget, no sendMessage);
// with widgets off, only plain text (sendMessage, no sendWidget).
func TestBriefingSenderSendsExactlyOneMessage(t *testing.T) {
	for _, on := range []bool{true, false} {
		var sawWidget, sawText bool
		tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/sendWidget"):
				sawWidget = true
				w.Write([]byte(`{"ok":true,"result":{"message_id":5}}`))
			case strings.HasSuffix(r.URL.Path, "/sendMessage"):
				sawText = true
				w.Write([]byte(`{"ok":true,"result":{}}`))
			default:
				w.Write([]byte(`{"ok":true,"result":{}}`))
			}
		}))
		tg := telegram.New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
		tg.BaseURL = tgSrv.URL

		wSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/forecast":
				w.Write([]byte(`{"daily":{"temperature_2m_max":[6.9],"temperature_2m_min":[-2.3],"precipitation_sum":[0.0],"windspeed_10m_max":[15.6]}}`))
			case "/air-quality":
				w.Write([]byte(`{"current":{"pm2_5":7.3,"european_aqi":25}}`))
			}
		}))
		wc := &weather.Client{HTTP: wSrv.Client(), ForecastURL: wSrv.URL + "/forecast", AirQualityURL: wSrv.URL + "/air-quality"}

		st, err := store.Open(t.TempDir(), testKey)
		if err != nil {
			t.Fatal(err)
		}
		loc, _ := time.LoadLocation("Asia/Almaty")
		log := slog.New(slog.NewTextHandler(io.Discard, nil))
		ag := agent.New(&stubLLM{text: "доброе утро"}, kino.New(), wc, rates.New(), st, loc, 1, log, nil)
		if err := st.SetCity("tg:42", 1); err != nil {
			t.Fatal(err)
		}
		a := &app{cfg: &config.Config{TGWidgets: on}, log: log, agent: ag, actions: &action.Store{}}
		bs := briefingSender{a: a, r: router{tg: tg}}

		if err := bs.Send(context.Background(), "tg:42", "доброе утро"); err != nil {
			t.Fatal(err)
		}
		tgSrv.Close()
		wSrv.Close()

		if on && (!sawWidget || sawText) {
			t.Fatalf("widgets on: sawWidget=%v sawText=%v, want widget only", sawWidget, sawText)
		}
		if !on && (sawWidget || !sawText) {
			t.Fatalf("widgets off: sawWidget=%v sawText=%v, want text only", sawWidget, sawText)
		}
	}
}

// TestRichManagerSendBriefingNow checks the send_briefing_now wiring end to
// end: richManager composes the text itself (agent.Agent.Briefing) and
// delivers it through the same widget-or-text path as the daily schedule.
func TestRichManagerSendBriefingNow(t *testing.T) {
	var sawWidget bool
	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendWidget") {
			sawWidget = true
			w.Write([]byte(`{"ok":true,"result":{"message_id":5}}`))
			return
		}
		w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer tgSrv.Close()
	tg := telegram.New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	tg.BaseURL = tgSrv.URL

	wSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/forecast":
			w.Write([]byte(`{"daily":{"temperature_2m_max":[6.9],"temperature_2m_min":[-2.3],"precipitation_sum":[0.0],"windspeed_10m_max":[15.6]}}`))
		case "/air-quality":
			w.Write([]byte(`{"current":{"pm2_5":7.3,"european_aqi":25}}`))
		}
	}))
	defer wSrv.Close()
	wc := &weather.Client{HTTP: wSrv.Client(), ForecastURL: wSrv.URL + "/forecast", AirQualityURL: wSrv.URL + "/air-quality"}

	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ag := agent.New(&stubLLM{text: "x"}, kino.New(), wc, rates.New(), st, loc, 1, log, nil)
	if err := st.SetCity("tg:42", 1); err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &config.Config{TGWidgets: true}, log: log, agent: ag, actions: &action.Store{}}
	rm := newRichManager(a, router{tg: tg}, nil)

	if err := rm.SendBriefingNow(context.Background(), "tg:42"); err != nil {
		t.Fatal(err)
	}
	if !sawWidget {
		t.Fatal("send_briefing_now must deliver through the widget-or-text path")
	}
}
