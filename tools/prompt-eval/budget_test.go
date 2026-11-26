package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rauan/ziz/internal/claude"
)

type budgetFake struct {
	calls  int
	tokens int
}

func (f *budgetFake) Create(_ context.Context, _ claude.Request) (*claude.Response, error) {
	f.calls++
	r := &claude.Response{}
	r.Usage.InputTokens = f.tokens
	r.Usage.OutputTokens = 2
	return r, nil
}

func TestInputTokenBudget(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		limit, tokens, allowed int
	}{
		{"unlimited", 0, 7, 3}, {"below", 10, 4, 3}, {"exact", 10, 5, 2}, {"overshoot", 10, 11, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &budgetFake{tokens: tc.tokens}
			rec := &recordingLLM{real: fake, maxInputTokens: tc.limit}
			for i := 0; i < tc.allowed; i++ {
				if _, err := rec.Create(context.Background(), claude.Request{}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.limit != 0 {
				if _, err := rec.Create(context.Background(), claude.Request{}); err == nil {
					t.Fatal("expected budget error")
				}
			}
			if fake.calls != tc.allowed || rec.reqs != tc.allowed || rec.in != tc.allowed*tc.tokens {
				t.Fatalf("calls=%d requests=%d input=%d", fake.calls, rec.reqs, rec.in)
			}
			path := filepath.Join(t.TempDir(), "results.json")
			if err := writeCheckpoint(path, nil, rec); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var snapshot struct {
				Usage struct {
					Requests int `json:"requests"`
					Input    int `json:"input_tokens"`
				} `json:"usage"`
			}
			if err := json.Unmarshal(data, &snapshot); err != nil {
				t.Fatal(err)
			}
			if snapshot.Usage.Requests != tc.allowed || snapshot.Usage.Input != tc.allowed*tc.tokens {
				t.Fatalf("usage: %+v", snapshot.Usage)
			}
		})
	}
}
