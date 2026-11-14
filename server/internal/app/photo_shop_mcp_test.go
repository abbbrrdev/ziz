package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/mcp"
	"github.com/rauan/ziz/internal/photo"
)

func TestMCPPhotoShopperFillsRequiredWebSearchInputs(t *testing.T) {
	var got map[string]json.RawMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ID     *int64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if request.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}

		var result any
		switch request.Method {
		case "initialize":
			result = map[string]any{}
		case "tools/list":
			result = map[string]any{"tools": []mcp.Tool{{
				Name: "web_search",
				InputSchema: json.RawMessage(`{
                    "type":"object",
                    "required":["objective","search_queries"],
                    "additionalProperties":false,
                    "properties":{
                        "objective":{"type":"string"},
                        "search_queries":{"type":"array","items":{"type":"string"}}
                    }
                }`),
			}}}
		case "tools/call":
			var call struct {
				Name      string                     `json:"name"`
				Arguments map[string]json.RawMessage `json:"arguments"`
			}
			if err := json.Unmarshal(request.Params, &call); err != nil || call.Name != "web_search" {
				result = photoShopMCPError("unexpected web_search call")
				break
			}
			got = call.Arguments
			if len(got["objective"]) == 0 || len(got["search_queries"]) == 0 {
				result = photoShopMCPError("Missing required argument: objective. web_search requires both objective and search_queries.")
				break
			}
			result = map[string]any{"content": []map[string]string{{"type": "text", "text": `{"results":[{"title":"Кроссовки","price":"39 990 ₸","url":"https://shop.example.kz/shoes"}]}`}}}
		default:
			http.Error(w, "unexpected MCP method", http.StatusBadRequest)
			return
		}
		response := map[string]any{"jsonrpc": "2.0", "id": *request.ID, "result": result}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Errorf("write MCP response: %v", err)
		}
	}))
	defer srv.Close()

	client := mcp.New("search", srv.URL, "")
	client.HTTP = srv.Client()
	if err := client.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	tools, err := client.ListTools(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	shopper := newMCPPhotoShopper([]agent.MCPServer{{Name: "search", Client: client, Tools: tools}})
	results, err := shopper.Search(context.Background(), photo.ProductDescription{
		Type: "кроссовки", Color: "белые", Material: "кожа", Features: []string{"толстая подошва"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].URL != "https://shop.example.kz/shoes" {
		t.Fatalf("results = %#v", results)
	}

	var objective string
	if err := json.Unmarshal(got["objective"], &objective); err != nil {
		t.Fatalf("objective = %s: %v", got["objective"], err)
	}
	if !strings.Contains(objective, "Найти, где купить в Казахстане") || !strings.Contains(objective, "кроссовки") || !strings.Contains(objective, "цены в тенге") {
		t.Fatalf("objective = %q", objective)
	}
	var queries []string
	if err := json.Unmarshal(got["search_queries"], &queries); err != nil {
		t.Fatalf("search_queries = %s: %v", got["search_queries"], err)
	}
	if len(queries) != 1 || !strings.Contains(queries[0], "купить Казахстан") {
		t.Fatalf("search_queries = %q", queries)
	}
}

func TestWebSearchInputReportsChangedRequiredSchema(t *testing.T) {
	input := parseWebSearchInput(json.RawMessage(`{
            "type":"object",
            "required":["objective","search_queries","country"],
            "properties":{"objective":{},"search_queries":{},"country":{}}
	        }`))
	_, err := input.arguments(photo.ProductDescription{Type: "футболка"})
	if err == nil || !strings.Contains(err.Error(), "country") {
		t.Fatalf("schema change error = %v", err)
	}
}

func photoShopMCPError(text string) map[string]any {
	return map[string]any{"isError": true, "content": []map[string]string{{"type": "text", "text": text}}}
}
