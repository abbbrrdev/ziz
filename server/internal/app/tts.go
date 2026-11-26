package app

import (
	"regexp"
	"strings"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/speech"
)

var (
	voiceURLRe        = regexp.MustCompile(`(?i)https?://\S+`)
	voiceCodeRe       = regexp.MustCompile("(?s)```.*?```")
	voiceInlineCodeRe = regexp.MustCompile("`[^`]*`")
	voiceLinkRe       = regexp.MustCompile(`\[[^\]]*\]\([^)]*\)`)
)

func newSpeechClient(cfg *config.Config) *speech.Client {
	c := speech.New(cfg.OpenAIKey, cfg.STTModel)
	if c != nil && cfg.TTSVoice != "" {
		c.TTSVoice = cfg.TTSVoice
	}
	return c
}

func voiceReplyCommand(text string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "отвечай голосом", "отвечай мне голосом", "дауыспен жауап бер", "reply with voice", "reply by voice":
		return "on", true
	case "отвечай текстом", "отвечай мне текстом", "мәтінмен жауап бер", "reply with text", "reply by text":
		return "off", true
	default:
		return "", false
	}
}

// voiceReplyText keeps the spoken part short and avoids reading URLs, tables,
// and code aloud. The full answer remains in the accompanying text bubble.
func voiceReplyText(answer string) string {
	runes := []rune(answer)
	needsSummary := len(runes) > 600 || strings.Contains(answer, "http://") || strings.Contains(answer, "https://") ||
		strings.Contains(answer, "```") || strings.Contains(answer, "|") || strings.Contains(answer, "`")
	if !needsSummary {
		return answer
	}
	clean := voiceCodeRe.ReplaceAllString(answer, " ")
	clean = voiceLinkRe.ReplaceAllString(clean, " ")
	clean = voiceURLRe.ReplaceAllString(clean, " ")
	clean = voiceInlineCodeRe.ReplaceAllString(clean, " ")
	lines := strings.Split(clean, "\n")
	var prose []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.Contains(line, "|") || strings.HasPrefix(line, "#") {
			continue
		}
		prose = append(prose, line)
	}
	clean = strings.Join(prose, " ")
	fields := strings.Fields(clean)
	var out []string
	for _, word := range fields {
		if len([]rune(strings.Join(append(out, word), " "))) > 320 {
			break
		}
		out = append(out, word)
		if strings.HasSuffix(word, ".") || strings.HasSuffix(word, "!") || strings.HasSuffix(word, "?") {
			if len(out) >= 8 {
				break
			}
		}
	}
	short := strings.TrimSpace(strings.Join(out, " "))
	if short == "" {
		return "Коротко: подробности отправил текстом."
	}
	if len(fields) > len(out) && !strings.HasSuffix(short, ".") && !strings.HasSuffix(short, "!") && !strings.HasSuffix(short, "?") {
		short += "…"
	}
	return "Коротко: " + short
}
