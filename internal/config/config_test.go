package config

import "testing"

func TestNormalizeHandle(t *testing.T) {
	for in, want := range map[string]string{
		"+7 (771) 306-16-16":  "+77713061616",
		"87713061616":         "+77713061616",
		"77713061616":         "+77713061616",
		" Ziz.Bot@iCloud.com": "ziz.bot@icloud.com",
		"@Rauan":              "@rauan",
		"tg:123456":           "tg:123456",
		"":                    "",
	} {
		if got := NormalizeHandle(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestLoadChannels(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("TELEGRAM_BOT_TOKEN", "123:abc")
	t.Setenv("ZIZ_ALLOWED_HANDLES", "@Rauan, +7 771 306 16 16")
	c, err := Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	if c.Provider != ProviderOpenAI || c.Model != "gpt-6-luna" || !c.Has(ChannelTelegram) || c.Has(ChannelIMessage) {
		t.Fatalf("%+v", c)
	}
	if !c.Allowed("tg:999", "@rauan") || !c.Allowed("87713061616") || c.Allowed("tg:999", "@stranger") {
		t.Fatal("allow-list")
	}

	t.Setenv("ZIZ_CHANNEL", "telegram,imessage")
	if c, _ = Load("x"); len(c.Channels) != 2 {
		t.Fatalf("channels %v", c.Channels)
	}
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	if _, err = Load("x"); err == nil {
		t.Fatal("telegram without token must fail")
	}
}
