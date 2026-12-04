package telegram

import "testing"

func TestTelegramMentionNamesUTF16(t *testing.T) {
	names := telegramMentionNames("😀 @Bek привет", []tgEntity{{Type: "mention", Offset: 3, Length: 4}, {Type: "mention", Offset: 100, Length: 4}})
	if len(names) != 1 || names[0] != "Bek" {
		t.Fatalf("names = %v", names)
	}
}
