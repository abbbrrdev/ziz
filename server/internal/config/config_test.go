package config

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

// TestLoadRequiresSecretKey is задача 54's explicit "нет ключа → отказ
// старта, а не запись в открытом виде" (docs/security-audit-2026-11.md
// №12): ZIZ_SECRET_KEY is required unconditionally now, not just for the
// features that used to opt into it individually.
func TestLoadRequiresSecretKey(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_SECRET_KEY", "")
	if _, err := Load("does-not-exist.env"); err == nil || !strings.Contains(err.Error(), "ZIZ_SECRET_KEY") {
		t.Fatalf("err = %v, want a ZIZ_SECRET_KEY error", err)
	}
	t.Setenv("ZIZ_SECRET_KEY", "not base64!!")
	if _, err := Load("x"); err == nil {
		t.Fatal("want an error for invalid base64")
	}
	t.Setenv("ZIZ_SECRET_KEY", base64.StdEncoding.EncodeToString([]byte("too short")))
	if _, err := Load("x"); err == nil {
		t.Fatal("want an error for a wrong-length key")
	}
}

func TestNormalizeHandle(t *testing.T) {
	for in, want := range map[string]string{
		"+7 (771) 306-16-16":  "+77713061616",
		"87713061616":         "+77713061616",
		"77713061616":         "+77713061616",
		" Ziz.Bot@iCloud.com": "ziz.bot@icloud.com",
		"@Rauan":              "@rauan",
		"tg:123456":           "tg:123456",
		"tgg:-100123":         "tgg:-100123",
		"wag:123@g.us":        "wag:123@g.us",
		"img:chat-guid":       "img:chat-guid",
		"":                    "",
	} {
		if got := NormalizeHandle(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestDefaultLocalNoThink(t *testing.T) {
	for model, want := range map[string]bool{
		"qwen3:30b-a3b":                      true,
		"qwen3:30b-a3b-instruct-2507-q4_K_M": false,
		"Qwen3:8b-INSTRUCT":                  false,
		"llama3.1:8b":                        false,
	} {
		if got := defaultLocalNoThink(model); got != want {
			t.Errorf("defaultLocalNoThink(%q) = %t, want %t", model, got, want)
		}
	}
}

func TestLoadIMessageRelaySettings(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_CHANNEL", "telegram,imessage")
	t.Setenv("TELEGRAM_BOT_TOKEN", "123:abc")
	t.Setenv("ZIZ_IMESSAGE", "on")
	t.Setenv("ZIZ_IMESSAGE_ADDR", "100.95.143.21:8789")
	t.Setenv("ZIZ_IMESSAGE_RELAY_TOKEN", "12345678901234567890123456789012")
	c, err := Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	if !c.IMessage || c.IMessageAddr != "100.95.143.21:8789" || c.IMessageRelayAlertAfter != 5*time.Minute || c.IMessageRelayAlertRepeat != 2*time.Hour {
		t.Fatalf("iMessage relay = %#v", c)
	}
	want := sha256.Sum256([]byte("12345678901234567890123456789012"))
	if c.IMessageRelayTokenHash != want {
		t.Fatal("relay token was not hashed")
	}
	t.Setenv("ZIZ_IMESSAGE", "maybe")
	if _, err := Load("x"); err == nil {
		t.Fatal("invalid iMessage mode accepted")
	}
	t.Setenv("ZIZ_IMESSAGE", "on")
	t.Setenv("ZIZ_IMESSAGE_RELAY_ALERT_AFTER", "never")
	if _, err := Load("x"); err == nil {
		t.Fatal("invalid relay alert duration accepted")
	}
	t.Setenv("ZIZ_IMESSAGE_RELAY_ALERT_AFTER", "5m")
	t.Setenv("ZIZ_IMESSAGE_RELAY_ALERT_REPEAT", "never")
	if _, err := Load("x"); err == nil {
		t.Fatal("invalid relay alert repeat accepted")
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
	if c.BrowserMax != 2 || c.BrowserBin != "google-chrome-stable" {
		t.Fatalf("browser defaults: max=%d bin=%q", c.BrowserMax, c.BrowserBin)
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

func TestLoadOnboardingAccess(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_ACCESS", "open")
	t.Setenv("ZIZ_NEW_USERS_PER_DAY", "7")
	t.Setenv("ZIZ_INVITES_PER_USER", "2")
	t.Setenv("ZIZ_PRIVACY_URL", "https://ziz.example/privacy")
	t.Setenv("ZIZ_PRIVACY_VERSION", "2026-11")
	c, err := Load("does-not-exist.env")
	if err != nil || c.Access != "open" || c.NewUsersPerDay != 7 || c.InvitesPerUser != 2 || c.PrivacyVersion != "2026-11" {
		t.Fatalf("onboarding config = %#v, err=%v", c, err)
	}
	t.Setenv("ZIZ_ACCESS", "outside")
	if _, err := Load("does-not-exist.env"); err == nil {
		t.Fatal("invalid access mode accepted")
	}
	t.Setenv("ZIZ_ACCESS", "invite")
	t.Setenv("ZIZ_NEW_USERS_PER_DAY", "-1")
	if _, err := Load("does-not-exist.env"); err == nil {
		t.Fatal("negative open limit accepted")
	}
}

// TestLoadPrivacyURLDefaultsToFullPublicURL covers the fix: an unset
// ZIZ_PRIVACY_URL used to default to the bare path "/privacy", which
// Telegram renders as a bot command (a message starting with "/") rather
// than a link when relayed in the onboarding greeting.
func TestLoadPrivacyURLDefaultsToFullPublicURL(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")

	t.Setenv("ZIZ_PUBLIC_URL", "https://ziz.example.kz")
	c, err := Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	if c.PrivacyURL != "https://ziz.example.kz/privacy" {
		t.Errorf("PrivacyURL = %q, want a full URL built from ZIZ_PUBLIC_URL", c.PrivacyURL)
	}

	// A trailing slash on ZIZ_PUBLIC_URL must not produce a doubled slash.
	t.Setenv("ZIZ_PUBLIC_URL", "https://ziz.example.kz/")
	c, err = Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	if c.PrivacyURL != "https://ziz.example.kz/privacy" {
		t.Errorf("PrivacyURL = %q, want no doubled slash", c.PrivacyURL)
	}

	// An explicit ZIZ_PRIVACY_URL always wins over ZIZ_PUBLIC_URL.
	t.Setenv("ZIZ_PRIVACY_URL", "https://other.example/policy")
	c, err = Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	if c.PrivacyURL != "https://other.example/policy" {
		t.Errorf("PrivacyURL = %q, want the explicit override", c.PrivacyURL)
	}
	t.Setenv("ZIZ_PRIVACY_URL", "")

	// With neither set (local dev/CLI, no public host at all) the bare path
	// is the only thing left to fall back to — it just never reaches a
	// messenger as a bot command, since that always implies ZIZ_PUBLIC_URL.
	t.Setenv("ZIZ_PUBLIC_URL", "")
	c, err = Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	if c.PrivacyURL != "/privacy" {
		t.Errorf("PrivacyURL = %q, want the bare-path fallback with no public host", c.PrivacyURL)
	}
}

func TestLoadTTSSettings(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_TTS", "on")
	t.Setenv("ZIZ_TTS_VOICE", "nova")
	t.Setenv("ZIZ_TTS_SPEED", "0.8")
	c, err := Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	if !c.TTS || c.TTSVoice != "nova" || c.TTSSpeed != 0.8 {
		t.Fatalf("TTS settings = %#v", c)
	}
	t.Setenv("ZIZ_TTS", "off")
	c, err = Load("does-not-exist.env")
	if err != nil || c.TTS {
		t.Fatalf("off setting: config=%#v err=%v", c, err)
	}
	t.Setenv("ZIZ_TTS_SPEED", "5")
	if _, err := Load("does-not-exist.env"); err == nil {
		t.Fatal("out-of-range TTS speed accepted")
	}
}

func TestLoadBrowserMaxMustBePositive(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_BROWSER_MAX", "0")
	if _, err := Load("does-not-exist.env"); err == nil {
		t.Fatal("zero browser sessions accepted")
	}
}

func TestLoadGovFlag(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_GOV", "on")
	c, err := Load("does-not-exist.env")
	if err != nil || !c.Gov {
		t.Fatalf("gov = %#v, err = %v", c, err)
	}
	t.Setenv("ZIZ_GOV", "maybe")
	if _, err := Load("x"); err == nil {
		t.Fatal("invalid gov flag accepted")
	}
}

func TestLoadMCPServers(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_MCP_SERVERS", "search=https://mcp.parallel.ai/mcp, docs = https://example.com/mcp ")
	t.Setenv("ZIZ_MCP_SEARCH_API_KEY", "parallel-secret")
	t.Setenv("ZIZ_MCP_DOCS_TOKEN", "secret")
	c, err := Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.MCPServers) != 2 {
		t.Fatalf("servers = %+v", c.MCPServers)
	}
	if c.MCPServers[0] != (MCPServer{Name: "search", URL: "https://mcp.parallel.ai/mcp", Token: "parallel-secret"}) {
		t.Fatalf("search = %+v", c.MCPServers[0])
	}
	if c.MCPServers[1] != (MCPServer{Name: "docs", URL: "https://example.com/mcp", Token: "secret"}) {
		t.Fatalf("docs = %+v", c.MCPServers[1])
	}
	t.Setenv("ZIZ_MCP_SEARCH_TOKEN", "legacy-token")
	t.Setenv("ZIZ_MCP_SEARCH_API_KEY", "")
	c, err = Load("does-not-exist.env")
	if err != nil || c.MCPServers[0].Token != "legacy-token" {
		t.Fatalf("legacy search token = %+v, err=%v", c.MCPServers, err)
	}

	t.Setenv("ZIZ_MCP_SERVERS", "badentry")
	if _, err = Load("x"); err == nil {
		t.Fatal("entry without '=' must fail")
	}
}

func TestLoadBrowserbaseSettings(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_BROWSERBASE", "on")
	t.Setenv("ZIZ_MCP_BROWSER_API_KEY", "browser-secret")
	t.Setenv("ZIZ_BROWSER_MAX_STEPS", "9")
	t.Setenv("ZIZ_BROWSER_DAILY_SESSIONS", "2")
	t.Setenv("ZIZ_BROWSER_DENY_DOMAINS", "bank.example, .market.example ")
	c, err := Load("does-not-exist.env")
	if err != nil || !c.Browserbase || c.BrowserMCP.Name != "browser" || c.BrowserMCP.URL != "https://mcp.browserbase.com/mcp" || c.BrowserMCP.Token != "browser-secret" || c.BrowserMaxSteps != 9 || c.BrowserDailySessions != 2 {
		t.Fatalf("browserbase config = %#v, %v", c, err)
	}
	if len(c.MCPServers) != 0 || c.BrowserDenyDomains[len(c.BrowserDenyDomains)-1] != "market.example" {
		t.Fatalf("browserbase MCP leaked into generic tools or deny list malformed: %#v", c)
	}
	t.Setenv("ZIZ_MCP_BROWSER_API_KEY", "")
	if _, err := Load("x"); err == nil {
		t.Fatal("Browserbase without API key was accepted")
	}
	t.Setenv("ZIZ_BROWSERBASE", "sometimes")
	if _, err := Load("x"); err == nil {
		t.Fatal("invalid Browserbase flag was accepted")
	}
}

func TestLoadDesktopSnapshotMaxNodes(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	c, err := Load("does-not-exist.env")
	if err != nil || c.DesktopSnapshotMaxNodes != 300 {
		t.Fatalf("defaults = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_DESKTOP_SNAPSHOT_MAX_NODES", "50")
	c, err = Load("does-not-exist.env")
	if err != nil || c.DesktopSnapshotMaxNodes != 50 {
		t.Fatalf("explicit = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_DESKTOP_SNAPSHOT_MAX_NODES", "0")
	if _, err := Load("does-not-exist.env"); err == nil {
		t.Fatal("non-positive ZIZ_DESKTOP_SNAPSHOT_MAX_NODES accepted")
	}
}

func TestLoadGoogleMailRequiresPublicURLAndSecretKey(t *testing.T) {
	t.Setenv("ZIZ_SECRET_KEY", "") // this test is specifically about the missing-key path
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_GOOGLE_CLIENT_ID", "client-1")
	t.Setenv("ZIZ_GOOGLE_CLIENT_SECRET", "secret-1")
	if _, err := Load("does-not-exist.env"); err == nil {
		t.Fatal("Google client without ZIZ_PUBLIC_URL/ZIZ_SECRET_KEY must fail")
	}

	t.Setenv("ZIZ_PUBLIC_URL", "https://ziz.example.kz/")
	if _, err := Load("x"); err == nil {
		t.Fatal("still missing ZIZ_SECRET_KEY")
	}

	t.Setenv("ZIZ_SECRET_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=") // 32 zero bytes, base64
	c, err := Load("x")
	if err != nil {
		t.Fatal(err)
	}
	if c.PublicURL != "https://ziz.example.kz" { // trailing slash trimmed
		t.Fatalf("PublicURL = %q", c.PublicURL)
	}
	if len(c.SecretKey) != 32 {
		t.Fatalf("SecretKey len = %d", len(c.SecretKey))
	}
	if c.MailPoll.String() != "5m0s" || c.MailNotifyLimit != 5 {
		t.Fatalf("defaults: poll=%v limit=%d", c.MailPoll, c.MailNotifyLimit)
	}
}

func TestLoadWithoutGoogleDoesNotRequirePublicURL(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	c, err := Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	if c.PublicURL != "" || c.GoogleClientID != "" {
		t.Fatalf("%+v", c)
	}
}

func TestLoadOperatorDisplayNames(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_OPERATORS", "tg:123=Аня, tg:456=Рауан, tg:789")
	c, err := Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	if c.Operators["tg:123"] != "Аня" || c.Operators["tg:456"] != "Рауан" || c.Operators["tg:789"] != "" {
		t.Fatalf("operators = %#v", c.Operators)
	}
}

func TestLoadUsageSettings(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_USAGE", "on")
	t.Setenv("ZIZ_USAGE_DAILY_REPORT", "23:00")
	t.Setenv("ZIZ_USAGE_DAILY_LIMIT_USD", "4.25")
	c, err := Load("does-not-exist.env")
	if err != nil || !c.Usage || c.UsageDailyReport != "23:00" || c.UsageDailyLimitUSD != 4.25 {
		t.Fatalf("usage config = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_USAGE_DAILY_REPORT", "tonight")
	if _, err := Load("x"); err == nil {
		t.Fatal("invalid daily usage report time accepted")
	}
	t.Setenv("ZIZ_USAGE_DAILY_REPORT", "off")
	t.Setenv("ZIZ_USAGE_DAILY_LIMIT_USD", "-1")
	if _, err := Load("x"); err == nil {
		t.Fatal("negative usage limit accepted")
	}
}

func TestLoadGroupSettings(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_GROUPS", "test")
	t.Setenv("ZIZ_GROUP_ALLOW", "tgg:-100123,wag:123@g.us")
	t.Setenv("ZIZ_GROUP_MAX_DAY", "7")
	c, err := Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	if c.Groups != "test" || !c.GroupAllow["tgg:-100123"] || !c.GroupAllow["wag:123@g.us"] || c.GroupMaxDay != 7 {
		t.Fatalf("group config = %#v", c)
	}
	t.Setenv("ZIZ_IMESSAGE_GROUPS", "on")
	if c, err = Load("x"); err != nil || !c.IMessageGroups {
		t.Fatalf("imessage groups = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_GROUPS", "sometimes")
	if _, err := Load("x"); err == nil {
		t.Fatal("invalid group mode accepted")
	}
}

func TestLoadGroupCatchupRequiresEncryptedRetention(t *testing.T) {
	t.Setenv("ZIZ_SECRET_KEY", "")
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_GROUPS", "test")
	t.Setenv("ZIZ_GROUP_CATCHUP", "on")
	if _, err := Load("does-not-exist.env"); err == nil {
		t.Fatal("catchup without ZIZ_SECRET_KEY was accepted")
	}
	t.Setenv("ZIZ_SECRET_KEY", base64.StdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	t.Setenv("ZIZ_GROUP_HISTORY_HOURS", "12")
	c, err := Load("does-not-exist.env")
	if err != nil || !c.GroupCatchup || c.GroupHistoryHours != 12 {
		t.Fatalf("group catchup config = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_GROUP_HISTORY_HOURS", "49")
	if _, err := Load("does-not-exist.env"); err == nil {
		t.Fatal("retention above 48 hours was accepted")
	}
}

func TestLoadMemorySettingsRequireEncryption(t *testing.T) {
	t.Setenv("ZIZ_SECRET_KEY", "")
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_MEMORY", "on")
	if _, err := Load("does-not-exist.env"); err == nil {
		t.Fatal("memory without ZIZ_SECRET_KEY was accepted")
	}
	t.Setenv("ZIZ_SECRET_KEY", base64.StdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	t.Setenv("ZIZ_MEMORY_RETENTION_DAYS", "31")
	t.Setenv("ZIZ_MEMORY_EMBEDDINGS", "ollama")
	t.Setenv("ZIZ_MEMORY_OLLAMA_MODEL", "nomic-embed-text")
	c, err := Load("does-not-exist.env")
	if err != nil || !c.Memory || c.MemoryRetentionDays != 31 || c.MemoryEmbeddings != "ollama" || c.MemoryOllamaModel != "nomic-embed-text" {
		t.Fatalf("memory config = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_MEMORY_RETENTION_DAYS", "0")
	if _, err := Load("does-not-exist.env"); err == nil {
		t.Fatal("zero memory retention was accepted")
	}
}

func TestLoadButtonsSetting(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_BUTTONS", "on")
	c, err := Load("does-not-exist.env")
	if err != nil || !c.Buttons {
		t.Fatalf("buttons config = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_BUTTONS", "sometimes")
	if _, err := Load("does-not-exist.env"); err == nil {
		t.Fatal("invalid buttons setting accepted")
	}
}

func TestLoadRFQSettings(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_RFQ", "on")
	t.Setenv("ZIZ_RFQ_TIMEOUT", "4h")
	c, err := Load("does-not-exist.env")
	if err != nil || !c.RFQ || c.RFQTimeout != 4*time.Hour {
		t.Fatalf("rfq config = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_RFQ_TIMEOUT", "0s")
	if _, err := Load("x"); err == nil {
		t.Fatal("zero RFQ timeout accepted")
	}
}

func TestLoadPhotoSettings(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_PHOTOS", "on")
	t.Setenv("ZIZ_PHOTO_SHOP", "on")
	t.Setenv("ZIZ_PHOTO_MODEL", "gpt-vision-test")
	c, err := Load("does-not-exist.env")
	if err != nil || !c.Photos || !c.PhotoShop || c.PhotoModel != "gpt-vision-test" {
		t.Fatalf("photo config = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_PHOTOS", "maybe")
	if _, err := Load("x"); err == nil {
		t.Fatal("invalid photo mode accepted")
	}
	t.Setenv("ZIZ_PHOTOS", "off")
	t.Setenv("ZIZ_PHOTO_SHOP", "on")
	if c, err = Load("x"); err != nil || !c.PhotoShop || c.Photos {
		t.Fatalf("photo shop without regular photo actions = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_PHOTO_SHOP", "maybe")
	if _, err := Load("x"); err == nil {
		t.Fatal("invalid photo shop mode accepted")
	}
}

func TestLoadStatementsSetting(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_STATEMENTS", "on")
	c, err := Load("does-not-exist.env")
	if err != nil || !c.Statements {
		t.Fatalf("statements config = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_STATEMENTS", "maybe")
	if _, err := Load("x"); err == nil {
		t.Fatal("invalid statements mode accepted")
	}
}

func TestLoadBirthdaySettings(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_BIRTHDAYS", "on")
	c, err := Load("does-not-exist.env")
	if err != nil || !c.Birthdays {
		t.Fatalf("birthday config = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_BIRTHDAYS", "maybe")
	if _, err := Load("x"); err == nil {
		t.Fatal("invalid birthday mode accepted")
	}
}

func TestLoadGTasksAndClassroomSettings(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_GTASKS", "on")
	if _, err := Load("does-not-exist.env"); err == nil {
		t.Fatal("ZIZ_GTASKS=on without ZIZ_GOOGLE_CLIENT_ID must fail")
	}
	t.Setenv("ZIZ_GOOGLE_CLIENT_ID", "client-1")
	t.Setenv("ZIZ_PUBLIC_URL", "https://ziz.example.kz")
	t.Setenv("ZIZ_SECRET_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	c, err := Load("does-not-exist.env")
	if err != nil || !c.GTasks || c.Classroom {
		t.Fatalf("gtasks-only config = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_GTASKS", "off")
	t.Setenv("ZIZ_CLASSROOM", "on")
	if c, err = Load("x"); err != nil || !c.GTasks || !c.Classroom {
		t.Fatalf("ZIZ_CLASSROOM=on should imply GTasks: %#v, %v", c, err)
	}
	t.Setenv("ZIZ_CLASSROOM", "maybe")
	if _, err := Load("x"); err == nil {
		t.Fatal("invalid classroom mode accepted")
	}
	t.Setenv("ZIZ_CLASSROOM", "off")
	t.Setenv("ZIZ_GTASKS", "maybe")
	if _, err := Load("x"); err == nil {
		t.Fatal("invalid gtasks mode accepted")
	}
}

func TestLoadElderSettings(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_ELDER", "on")
	c, err := Load("does-not-exist.env")
	if err != nil || !c.Elder || c.ElderCallsMaxDay != 4 {
		t.Fatalf("elder config = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_ELDER_CALLS_MAX_DAY", "2")
	if c, err = Load("x"); err != nil || c.ElderCallsMaxDay != 2 {
		t.Fatalf("elder calls max day = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_ELDER_CALLS_MAX_DAY", "0")
	if _, err := Load("x"); err == nil {
		t.Fatal("zero ZIZ_ELDER_CALLS_MAX_DAY accepted")
	}
	t.Setenv("ZIZ_ELDER_CALLS_MAX_DAY", "4")
	t.Setenv("ZIZ_ELDER", "maybe")
	if _, err := Load("x"); err == nil {
		t.Fatal("invalid elder mode accepted")
	}
}

func TestLoadHelpersSettings(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_HELPERS", "on")
	if _, err := Load("does-not-exist.env"); err == nil {
		t.Fatal("ZIZ_HELPERS=on without ZIZ_PUBLIC_URL must fail")
	}
	t.Setenv("ZIZ_PUBLIC_URL", "https://ziz.example.kz")
	c, err := Load("x")
	if err != nil || !c.Helpers || c.HelpersPerUser != 5 || c.HelpersMaxDay != 6 {
		t.Fatalf("helpers config = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_HELPERS_PER_USER", "3")
	t.Setenv("ZIZ_HELPERS_MAX_DAY", "2")
	if c, err = Load("x"); err != nil || c.HelpersPerUser != 3 || c.HelpersMaxDay != 2 {
		t.Fatalf("helpers limits = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_HELPERS_PER_USER", "0")
	if _, err := Load("x"); err == nil {
		t.Fatal("zero ZIZ_HELPERS_PER_USER accepted")
	}
	t.Setenv("ZIZ_HELPERS_PER_USER", "5")
	t.Setenv("ZIZ_HELPERS", "maybe")
	if _, err := Load("x"); err == nil {
		t.Fatal("invalid helpers mode accepted")
	}
}

func TestLoadDocsSettings(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_DOCS", "on")
	if _, err := Load("does-not-exist.env"); err == nil || !strings.Contains(err.Error(), "ZIZ_PUBLIC_URL") {
		t.Fatalf("docs without public URL: %v", err)
	}
	t.Setenv("ZIZ_PUBLIC_URL", "https://ziz.example.kz")
	c, err := Load("does-not-exist.env")
	if err != nil || !c.Docs || c.DocsPerUser != 20 {
		t.Fatalf("docs config = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_DOCS_PER_USER", "5")
	if c, err = Load("x"); err != nil || c.DocsPerUser != 5 {
		t.Fatalf("docs limit = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_DOCS_PER_USER", "0")
	if _, err := Load("x"); err == nil {
		t.Fatal("zero ZIZ_DOCS_PER_USER accepted")
	}
	t.Setenv("ZIZ_DOCS_PER_USER", "20")
	t.Setenv("ZIZ_DOCS", "maybe")
	if _, err := Load("x"); err == nil {
		t.Fatal("invalid ZIZ_DOCS mode accepted")
	}
}

func TestLoadTelegramBusinessSettings(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("TELEGRAM_BOT_TOKEN", "123:abc")
	t.Setenv("ZIZ_TG_BUSINESS", "on")
	t.Setenv("ZIZ_TG_BUSINESS_TEST_TO", "tg:123")
	c, err := Load("does-not-exist.env")
	if err != nil || !c.TGBusiness || c.TGBusinessTTLDays != 7 || c.TGBusinessTestTo != "tg:123" {
		t.Fatalf("telegram business = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_TG_BUSINESS_TTL_DAYS", "2")
	if c, err = Load("x"); err != nil || c.TGBusinessTTLDays != 2 {
		t.Fatalf("telegram business TTL = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_TG_BUSINESS_TTL_DAYS", "0")
	if _, err = Load("x"); err == nil {
		t.Fatal("zero Telegram Business TTL accepted")
	}
	t.Setenv("ZIZ_TG_BUSINESS_TTL_DAYS", "7")
	t.Setenv("ZIZ_TG_BUSINESS_TEST_TO", "+77001234567")
	if _, err = Load("x"); err == nil {
		t.Fatal("non-Telegram Business test target accepted")
	}
}

func TestLoadSitesSettings(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_SITES", "on")
	if _, err := Load("does-not-exist.env"); err == nil || !strings.Contains(err.Error(), "ZIZ_PUBLIC_URL") {
		t.Fatalf("sites without public URL: %v", err)
	}
	t.Setenv("ZIZ_PUBLIC_URL", "https://ziz.example.kz/")
	c, err := Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	if !c.Sites || c.PublicURL != "https://ziz.example.kz" {
		t.Fatalf("sites config = %#v", c)
	}
	t.Setenv("ZIZ_SITES", "maybe")
	if _, err := Load("does-not-exist.env"); err == nil {
		t.Fatal("invalid ZIZ_SITES must fail")
	}
}

func TestLoadRecipeGallerySettings(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_RECIPE_GALLERY", "on")
	if _, err := Load("does-not-exist.env"); err == nil || !strings.Contains(err.Error(), "ZIZ_PUBLIC_URL") {
		t.Fatalf("gallery without public URL: %v", err)
	}
	t.Setenv("ZIZ_PUBLIC_URL", "https://ziz.example.kz/")
	c, err := Load("does-not-exist.env")
	if err != nil || !c.RecipeGallery {
		t.Fatalf("gallery config = %#v, %v", c, err)
	}
	t.Setenv("ZIZ_RECIPE_GALLERY", "maybe")
	if _, err = Load("x"); err == nil {
		t.Fatal("invalid ZIZ_RECIPE_GALLERY must fail")
	}
}
