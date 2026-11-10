package desktop

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type navigationHands struct {
	urls        []string
	screenshots int
}

func (h *navigationHands) Do(_ context.Context, j Job) (Result, error) {
	if j.Kind == "screenshot" {
		h.screenshots++
	}
	return Result{Screenshot: "UE5H", OK: true}, nil
}

func (h *navigationHands) OpenURL(_ context.Context, url string) error {
	h.urls = append(h.urls, url)
	return nil
}
func (*navigationHands) GoBack(context.Context) error { return nil }
func (*navigationHands) Reload(context.Context) error { return nil }

func TestOpenURLFunctionNavigatesAndReturnsFreshScreenshot(t *testing.T) {
	var bodies []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		bodies = append(bodies, body)
		if len(bodies) == 1 {
			_, _ = w.Write([]byte(`{"id":"resp_1","output":[{"type":"function_call","call_id":"nav_1","name":"open_url","arguments":"{\"url\":\"https://kino.kz\"}"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"resp_2","output":[{"type":"message","content":[{"type":"output_text","text":"Готово"}]}]}`))
	}))
	defer server.Close()

	runner := NewOpenAIRunner("sk", "test")
	runner.BaseURL = server.URL
	hands := &navigationHands{}
	got, err := runner.Run(context.Background(), "открой кино", hands, Info{Name: "облачный браузер", OS: "linux"})
	if err != nil || got != "Готово" {
		t.Fatalf("Run = %q, %v", got, err)
	}
	if got := strings.Join(hands.urls, ","); got != "https://kino.kz" {
		t.Fatalf("open_url calls = %q", got)
	}
	if hands.screenshots != 2 { // initial screen and a new one after function_call
		t.Fatalf("screenshots = %d, want 2", hands.screenshots)
	}
	if len(bodies) != 2 {
		t.Fatalf("requests = %d", len(bodies))
	}
	if !hasTool(bodies[0], "computer") || !hasTool(bodies[0], "open_url") || !hasTool(bodies[0], "go_back") || !hasTool(bodies[0], "reload") {
		t.Fatalf("browser tools = %#v", bodies[0]["tools"])
	}
	if bodies[1]["previous_response_id"] != nil {
		t.Fatalf("navigation screenshot must start a fresh response: %#v", bodies[1])
	}
	input := bodies[1]["input"].([]any)
	if len(input) != 1 {
		t.Fatalf("fresh input = %#v", input)
	}
	message, ok := input[0].(map[string]any)
	if !ok || message["type"] != "message" || message["role"] != "user" {
		t.Fatalf("fresh message = %#v", input)
	}
	content := message["content"].([]any)
	if len(content) != 2 || content[0].(map[string]any)["type"] != "input_text" || !strings.Contains(content[0].(map[string]any)["text"].(string), "Навигация: Навигация выполнена.") || content[1].(map[string]any)["type"] != "input_image" {
		t.Fatalf("image message = %#v", message)
	}
}

func TestCloudBrowserHintsHaveNoAddressBarKeys(t *testing.T) {
	if hints := osHints("linux"); strings.Contains(hints, "CTRL+L") || strings.Contains(hints, "CTRL+T") || !strings.Contains(hints, "open_url") {
		t.Fatalf("linux hints = %q", hints)
	}
	if tools := runnerTools(false); len(tools) != 1 || tools[0]["type"] != "computer" {
		t.Fatalf("non-browser tools = %#v", tools)
	}
}

func TestOpenAIRunnerRetriesTimedOutResponse(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		call := calls
		mu.Unlock()
		if call == 1 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
		_, _ = w.Write([]byte(`{"id":"resp_ok","output":[]}`))
	}))
	defer server.Close()
	runner := NewOpenAIRunner("sk", "test")
	runner.BaseURL = server.URL
	runner.HTTP = &http.Client{Timeout: 10 * time.Millisecond}
	runner.RetryDelay = time.Millisecond
	resp, err := runner.create(context.Background(), item{"model": "test"})
	if err != nil || resp.ID != "resp_ok" {
		t.Fatalf("create = %#v, %v", resp, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}

func hasTool(body map[string]any, name string) bool {
	for _, raw := range body["tools"].([]any) {
		tool := raw.(map[string]any)
		if tool["type"] == name || tool["name"] == name {
			return true
		}
	}
	return false
}
