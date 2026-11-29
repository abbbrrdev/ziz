package agent

import (
	"context"
	"testing"

	"github.com/rauan/ziz/internal/claude"
)

func TestCompanyEscalationUsesNoTools(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{Content: []claude.Block{{Type: "text", Text: `{"handoff":true}`}}}}}
	a, _ := newTestAgent(t, llm)
	yes, err := a.CompanyEscalation(context.Background(), "Мне не понравилась работа мастера")
	if err != nil || !yes {
		t.Fatalf("handoff=%v err=%v", yes, err)
	}
	if len(llm.reqs) != 1 || len(llm.reqs[0].Tools) != 0 {
		t.Fatal("classification received tools")
	}
}
