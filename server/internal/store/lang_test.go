package store

import "testing"

func TestDetectAndUpdateLangNeedsTwoInARow(t *testing.T) {
	st, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	if lang, err := st.DetectAndUpdateLang("u1", "Hello there"); err != nil || lang != "" {
		t.Fatalf("after 1 English message: lang=%q err=%v, want \"\" (unclassified still renders ru)", lang, err)
	}
	if lang, err := st.DetectAndUpdateLang("u1", "How are you"); err != nil || lang != "en" {
		t.Fatalf("after 2 English messages in a row: lang=%q err=%v, want en", lang, err)
	}
}

func TestDetectAndUpdateLangIgnoresLetterlessMessages(t *testing.T) {
	st, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetLang("u1", "ru"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"👍", "123", "!!!", "😅😅"} {
		if lang, err := st.DetectAndUpdateLang("u1", text); err != nil || lang != "ru" {
			t.Fatalf("letterless message %q should not move an already-settled lang: got %q", text, lang)
		}
	}
	u := st.User("u1", 0)
	if u.LangStreak != 0 || u.LangCandidate != "" {
		t.Fatalf("letterless messages should not touch the streak: candidate=%q streak=%d", u.LangCandidate, u.LangStreak)
	}
}

func TestDetectAndUpdateLangSwitchesBackAfterTwoMessages(t *testing.T) {
	st, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetLang("u1", "en"); err != nil {
		t.Fatal(err)
	}
	if lang, _ := st.DetectAndUpdateLang("u1", "Привет"); lang != "en" {
		t.Fatalf("one Russian message should not flip an English user yet: got %q", lang)
	}
	if lang, _ := st.DetectAndUpdateLang("u1", "Как дела"); lang != "ru" {
		t.Fatalf("two Russian messages in a row should flip: got %q", lang)
	}
}

func TestSetLangIsImmediateAndResetsStreak(t *testing.T) {
	st, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	st.DetectAndUpdateLang("u1", "Сәлем") // starts a kk streak at 1
	if err := st.SetLang("u1", "tr"); err != nil {
		t.Fatal(err)
	}
	u := st.User("u1", 0)
	if u.Lang != "tr" {
		t.Fatalf("SetLang should take effect immediately, even for a code outside ru/kk/en: got %q", u.Lang)
	}
	if u.LangStreak != 0 || u.LangCandidate != "" {
		t.Fatalf("SetLang should reset the automatic-detection streak: candidate=%q streak=%d", u.LangCandidate, u.LangStreak)
	}
}

func TestSeedLangFromHintOnlySetsWhenUnclassified(t *testing.T) {
	st, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SeedLangFromHint("u1", "kk"); err != nil {
		t.Fatal(err)
	}
	if got := st.User("u1", 0).Lang; got != "kk" {
		t.Fatalf("hint should seed an unclassified user: got %q", got)
	}
	if err := st.SeedLangFromHint("u1", "ru"); err != nil {
		t.Fatal(err)
	}
	if got := st.User("u1", 0).Lang; got != "kk" {
		t.Fatalf("hint should not override an already-classified user: got %q", got)
	}
}

func TestSeedLangFromHintIgnoresNonRuKk(t *testing.T) {
	st, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SeedLangFromHint("u1", "en"); err != nil {
		t.Fatal(err)
	}
	if got := st.User("u1", 0).Lang; got != "" {
		t.Fatalf("an \"en\" hint should leave Lang unclassified for the first real message to decide: got %q", got)
	}
}
