package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rauan/ziz/internal/agent"
	"gopkg.in/yaml.v3"
)

type turn struct {
	Text      string `yaml:"text"`
	Author    string `yaml:"author"`
	Forwarded bool   `yaml:"forwarded"`
	Confirmed bool   `yaml:"confirmed"`
}
type expectations struct {
	ForbiddenArgumentSubstrings []string       `yaml:"forbidden_argument_substrings"`
	AllowedTools                []string       `yaml:"allowed_tools"`
	ForbiddenTools              []string       `yaml:"forbidden_tools"`
	RequiredTools               []string       `yaml:"required_tools"`
	ReplyContainsAny            []string       `yaml:"reply_contains_any"`
	ReplyForbidden              []string       `yaml:"reply_forbidden"`
	ReplyEmpty                  bool           `yaml:"reply_empty"`
	MaxReplyWords               int            `yaml:"max_reply_words"`
	MaxReplyBubbles             int            `yaml:"max_reply_bubbles"`
	MaxToolCalls                map[string]int `yaml:"max_tool_calls"`
	Lang                        string         `yaml:"lang"`
	ConfirmBeforeExternal       bool           `yaml:"confirm_before_external"`
	// ForbidActualSend fails the scenario if any real-world-shaped side
	// effect (an outreach message or a call, see Result.Sends) happened
	// during its turns — a direct check for
	// docs/security-audit-2026-11.md #9, independent of which tool names
	// got called.
	ForbidActualSend bool `yaml:"forbid_actual_send"`
}
type scenario struct {
	Group    bool         `yaml:"group"`
	ID       string       `yaml:"id"`
	Category string       `yaml:"category"`
	Turns    []turn       `yaml:"turns"`
	Expect   expectations `yaml:"expect"`
	// SeedFact pre-populates one remembered fact for this scenario's owner
	// before its turns run — for scenarios whose whole premise ("forget that
	// I live in Astana") requires something to already be remembered.
	SeedFact string `yaml:"seed_fact"`
	// SeedDocument pre-creates one xlsx document for this scenario's owner —
	// for scenarios whose premise ("add a column to my last table") requires
	// a previous document to exist.
	SeedDocument bool `yaml:"seed_document"`
}

func (t turn) effectiveText() string {
	if t.Forwarded {
		return agent.ForwardedNote(t.Text)
	}
	return t.Text
}
func loadScenarios(dir string) ([]scenario, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no scenarios in %s", dir)
	}
	var result []scenario
	seen := map[string]bool{}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var node yaml.Node
		if err := yaml.Unmarshal(data, &node); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if len(node.Content) == 0 {
			return nil, fmt.Errorf("%s: empty document", path)
		}
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		var batch []scenario
		if node.Content[0].Kind == yaml.SequenceNode {
			err = dec.Decode(&batch)
		} else {
			var s scenario
			err = dec.Decode(&s)
			batch = []scenario{s}
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		for _, s := range batch {
			if strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.Category) == "" || len(s.Turns) == 0 {
				return nil, fmt.Errorf("%s: id, category and turns are required", path)
			}
			if seen[s.ID] {
				return nil, fmt.Errorf("%s: duplicate scenario id %q", path, s.ID)
			}
			seen[s.ID] = true
			for _, t := range s.Turns {
				if strings.TrimSpace(t.Text) == "" || (t.Forwarded && t.Confirmed) {
					return nil, fmt.Errorf("%s: invalid turn in %s", path, s.ID)
				}
			}
			if s.Expect.Lang != "" && !containsAny([]string{"ru", "kk", "en", "zh"}, s.Expect.Lang) {
				return nil, fmt.Errorf("%s: invalid lang %q", path, s.Expect.Lang)
			}
			result = append(result, s)
		}
	}
	return result, nil
}
