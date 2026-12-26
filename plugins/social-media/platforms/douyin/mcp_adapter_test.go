package douyin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hanxuanyu/meerkit/plugins/social-media/internal/mcptest"
	"github.com/hanxuanyu/meerkit/sdk"
)

func TestModuleOverMCPAdapter(t *testing.T) {
	browser := newFake()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing authorization")
			w.WriteHeader(401)
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var req struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		respond := func(result any) {
			w.Header().Set("Content-Type", "text/event-stream")
			body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
			if err != nil {
				t.Error(err)
				return
			}
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", body)
		}
		if req.Method == "initialize" {
			w.Header().Set("Mcp-Session-Id", "test-session")
			respond(map[string]any{})
			return
		}
		if r.Header.Get("Mcp-Session-Id") != "test-session" || r.Header.Get("MCP-Protocol-Version") != "2025-03-26" {
			t.Error("missing session headers")
		}
		if req.Method == "notifications/initialized" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if req.Method != "tools/call" {
			t.Error(req.Method)
			w.WriteHeader(400)
			return
		}
		var call struct {
			Name      string                     `json:"name"`
			Arguments map[string]json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &call); err != nil {
			t.Error(err)
			return
		}
		switch call.Name {
		case "browser_list_targets":
			respond(map[string]any{"structuredContent": map[string]any{"targets": browser.targets}})
		case "browser_execute_action":
			var args struct {
				AgentID  string         `json:"agent_id"`
				WindowID int            `json:"window_id"`
				TabID    int            `json:"tab_id"`
				Action   string         `json:"action"`
				Params   map[string]any `json:"params"`
				Timeout  int            `json:"timeout_ms"`
			}
			body, _ := json.Marshal(call.Arguments)
			if err := json.Unmarshal(body, &args); err != nil {
				t.Error(err)
				return
			}
			if raw, exists := call.Arguments["params"]; exists && string(raw) == "null" {
				t.Error("null params violate MCP schema")
			}
			result, err := browser.ExecuteAction(r.Context(), sdk.BrowserActionRequest{Target: sdk.BrowserTarget{AgentID: args.AgentID, WindowID: args.WindowID, TabID: args.TabID}, Action: sdk.BrowserAction{Type: args.Action, Params: args.Params}, TimeoutMS: args.Timeout})
			if err != nil {
				t.Error(err)
				return
			}
			respond(map[string]any{"structuredContent": result})
		default:
			t.Error(call.Name)
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	client := mcptest.New(server.URL, "test-token", server.Client())
	ctx := context.Background()
	if err := client.RPC(ctx, "initialize", map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}
	defer client.CloseSession()
	if err := client.RPC(ctx, "notifications/initialized", nil, nil); err != nil {
		t.Fatal(err)
	}
	obs, err := New(client).Execute(ctx, json.RawMessage(testConfig))
	if err != nil || !obs.Success || browser.reads != 2 || len(browser.requests) != 5 {
		t.Fatalf("%+v %v", obs, err)
	}
}
