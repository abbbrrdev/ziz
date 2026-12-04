package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/group"
)

// GroupEval runs the production group worker synchronously with isolated state
// and a caller-supplied local endpoint; it never enables an external channel.
type GroupEval struct {
	manager *groupManager
	channel *groupEvalChannel
}

func NewGroupEval(ag *agent.Agent, dir, localURL, localModel, localKey string, localHTTP *http.Client) (*GroupEval, error) {
	key := []byte("01234567890123456789012345678901")
	store, err := group.Open(dir, key)
	if err != nil {
		return nil, err
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	a := &app{cfg: &config.Config{Groups: "live", GroupMaxDay: 1000, Location: loc, DataDir: dir, SecretKey: key, LocalURL: localURL, LocalModel: localModel, LocalKey: localKey}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), groups: store, agent: ag}
	d := &dispatcher{ctx: context.Background(), a: a}
	m := newGroupManager(a, d)
	m.smartHTTP = localHTTP
	ch := &groupEvalChannel{}
	m.AddChannel("telegram", ch)
	ag.SetGroupActions(m)
	return &GroupEval{manager: m, channel: ch}, nil
}
func (e *GroupEval) Handle(ctx context.Context, msg group.Message) []string {
	e.channel.replies = nil
	text := strings.ToLower(strings.TrimSpace(msg.Text))
	msg.AddressedToZiz = strings.HasPrefix(text, "зиз,") || strings.HasPrefix(text, "ziz,") || strings.HasPrefix(text, "/ziz")
	if prepared, ok := e.manager.prepareIncoming(msg); ok {
		e.manager.processGroupMessage(ctx, prepared)
	}
	return append([]string(nil), e.channel.replies...)
}

type groupEvalChannel struct{ replies []string }

func (c *groupEvalChannel) Reply(_ context.Context, _ group.Message, text, _ string) error {
	c.replies = append(c.replies, text)
	return nil
}
func (*groupEvalChannel) DirectMessage(context.Context, group.Author, string) error { return nil }
func (*groupEvalChannel) CreatePoll(context.Context, group.Message, string, []string, bool) (string, error) {
	return "eval", nil
}
func (*groupEvalChannel) ClosePoll(context.Context, group.Message, string) error { return nil }
func (*groupEvalChannel) Leave(context.Context, group.Message) error             { return nil }
func (*groupEvalChannel) Capabilities() group.Capabilities {
	return group.Capabilities{NativePolls: true}
}

// EvalGroupClassifier exercises the exact production prompt and JSON parser.
func EvalGroupClassifier(ctx context.Context, cfg *config.Config, text string, continuation bool) bool {
	a := &app{cfg: cfg, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	m := &groupManager{a: a, smart: map[string]*smartState{}}
	return m.smartClassify(ctx, group.Message{GroupID: "tgg:eval", Text: text}, []smartLine{{Author: "tg:1", Text: "Ищем подарок"}, {Author: "tg:2", Text: "Какой бюджет?"}}, continuation)
}
