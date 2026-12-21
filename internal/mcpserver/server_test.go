package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"errors"
	"github.com/hanxuanyu/meerkit/sdk"
	"meerkit/internal/browser"
)

const testToken = "test-mcp-token-with-at-least-32-characters"

type fakeBrowserController struct {
	agents         []browser.AgentInfo
	targets        sdk.BrowserTargets
	actionResult   sdk.BrowserActionResult
	actionRequest  sdk.BrowserActionRequest
	selectorResult sdk.BrowserSelectorCandidates
	captures       []sdk.BrowserNetworkSession
	stopResult     sdk.BrowserNetworkStopResult
}

func (f *fakeBrowserController) Agents() []browser.AgentInfo { return f.agents }
func (f *fakeBrowserController) Targets(context.Context, string) (sdk.BrowserTargets, error) {
	return f.targets, nil
}
func (f *fakeBrowserController) ExecuteAction(_ context.Context, request sdk.BrowserActionRequest) (sdk.BrowserActionResult, error) {
	f.actionRequest = request
	return f.actionResult, nil
}
func (f *fakeBrowserController) SelectorCandidates(context.Context, sdk.BrowserSelectorCandidatesRequest) (sdk.BrowserSelectorCandidates, error) {
	return f.selectorResult, nil
}
func (f *fakeBrowserController) StartNetworkCapture(_ context.Context, request sdk.BrowserNetworkStartRequest) (sdk.BrowserNetworkSession, error) {
	value := sdk.BrowserNetworkSession{ID: "capture-1", Target: request.Target, Status: "active"}
	f.captures = append(f.captures, value)
	return value, nil
}
func (f *fakeBrowserController) StopNetworkCapture(context.Context, string) (sdk.BrowserNetworkStopResult, error) {
	return f.stopResult, nil
}
func (f *fakeBrowserController) Captures() []sdk.BrowserNetworkSession { return f.captures }

func TestHandlerRequiresBearerToken(t *testing.T) {
	handler, err := New(&fakeBrowserController{}, Options{ValidateToken: func(_ context.Context, token string) error {
		if token != testToken {
			return errors.New("invalid")
		}
		return nil
	}, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	for _, authorization := range []string{"", "Bearer wrong-token"} {
		request := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)))
		request.Header.Set("Authorization", authorization)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("authorization %q status = %d, want %d", authorization, response.Code, http.StatusUnauthorized)
		}
	}
}

func TestConsoleHandlerUsesTheAdministratorTransportWithoutBearerToken(t *testing.T) {
	handler, err := New(&fakeBrowserController{}, Options{ValidateToken: func(_ context.Context, token string) error {
		if token != testToken {
			return errors.New("invalid")
		}
		return nil
	}, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/mcp/debug", bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"console","version":"1"}}}`)))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	response := httptest.NewRecorder()
	handler.ServeConsoleHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("console MCP status = %d, body = %s", response.Code, response.Body.String())
	}
	if response.Header().Get("Mcp-Session-Id") == "" {
		t.Fatal("console MCP did not return a session ID")
	}
}

func TestConsoleAndPublicNetworkCaptureOwnershipAreIsolated(t *testing.T) {
	handler, err := New(&fakeBrowserController{}, Options{ValidateToken: func(_ context.Context, token string) error {
		if token != testToken {
			return errors.New("invalid")
		}
		return nil
	}, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	initializePayload := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`
	publicInitialize := callMCP(t, handler, "", initializePayload)
	publicSessionID := publicInitialize.Header().Get("Mcp-Session-Id")
	if publicSessionID == "" {
		t.Fatalf("public initialize did not return a session ID: %s", publicInitialize.Body.String())
	}
	callMCP(t, handler, publicSessionID, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	publicStart := callMCP(t, handler, publicSessionID, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"browser_start_network_capture","arguments":{"tab_id":1}}}`)
	if publicStart.Code != http.StatusOK || !bytes.Contains(publicStart.Body.Bytes(), []byte(`"capture-1"`)) {
		t.Fatalf("public capture start = %d, body = %s", publicStart.Code, publicStart.Body.String())
	}

	consoleInitialize := callConsoleMCP(t, handler, "", initializePayload)
	consoleSessionID := consoleInitialize.Header().Get("Mcp-Session-Id")
	if consoleSessionID == "" {
		t.Fatalf("console initialize did not return a session ID: %s", consoleInitialize.Body.String())
	}
	callConsoleMCP(t, handler, consoleSessionID, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	consoleList := callConsoleMCP(t, handler, consoleSessionID, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"browser_list_network_captures","arguments":{}}}`)
	if !bytes.Contains(consoleList.Body.Bytes(), []byte(`"captures":[]`)) {
		t.Fatalf("console listed a capture owned by the public transport: %s", consoleList.Body.String())
	}
	consoleStop := callConsoleMCP(t, handler, consoleSessionID, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"browser_stop_network_capture","arguments":{"capture_id":"capture-1"}}}`)
	if !bytes.Contains(consoleStop.Body.Bytes(), []byte("not owned by this MCP server")) {
		t.Fatalf("console stopped or accepted a capture owned by the public transport: %s", consoleStop.Body.String())
	}
}

func TestMCPListsAndCallsBrowserTools(t *testing.T) {
	controller := &fakeBrowserController{agents: []browser.AgentInfo{{ID: "agent-1", Name: "Chrome"}}, actionResult: sdk.BrowserActionResult{Type: "page.info", Success: true, Data: map[string]any{"title": "Example"}}}
	handler, err := New(controller, Options{ValidateToken: func(_ context.Context, token string) error {
		if token != testToken {
			return errors.New("invalid")
		}
		return nil
	}, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	initialize := callMCP(t, handler, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	if initialize.Code != http.StatusOK {
		t.Fatalf("initialize status = %d, body = %s", initialize.Code, initialize.Body.String())
	}
	sessionID := initialize.Header().Get("Mcp-Session-Id")
	if sessionID == "" {
		t.Fatal("initialize did not return an MCP session ID")
	}
	initialized := callMCP(t, handler, sessionID, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if initialized.Code != http.StatusAccepted {
		t.Fatalf("initialized status = %d, body = %s", initialized.Code, initialized.Body.String())
	}
	toolsResponse := callMCP(t, handler, sessionID, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	var toolsPayload struct {
		Result struct {
			Tools []struct {
				Name        string         `json:"name"`
				Title       string         `json:"title"`
				Description string         `json:"description"`
				InputSchema map[string]any `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(toolsResponse.Body.Bytes(), &toolsPayload); err != nil {
		t.Fatal(err)
	}
	if len(toolsPayload.Result.Tools) != 8 {
		t.Fatalf("tool count = %d, want 8: %s", len(toolsPayload.Result.Tools), toolsResponse.Body.String())
	}
	catalog := ToolCatalog()
	if len(catalog) != len(toolsPayload.Result.Tools) {
		t.Fatalf("documentation catalog has %d tools, registered MCP server has %d", len(catalog), len(toolsPayload.Result.Tools))
	}
	registered := make(map[string]struct{}, len(toolsPayload.Result.Tools))
	descriptors := make(map[string]ToolDescriptor, len(catalog))
	for _, descriptor := range catalog {
		descriptors[descriptor.Name] = descriptor
	}
	for _, tool := range toolsPayload.Result.Tools {
		registered[tool.Name] = struct{}{}
		if tool.Title == "" || tool.Description == "" || tool.InputSchema["type"] != "object" {
			t.Fatalf("registered MCP tool is missing Chinese documentation or an object schema: %+v", tool)
		}
		descriptor, ok := descriptors[tool.Name]
		if !ok {
			t.Fatalf("registered MCP tool %q is missing from the documentation catalog", tool.Name)
		}
		if tool.Title != descriptor.Title || tool.Description != descriptor.Description {
			t.Fatalf("registered MCP metadata differs from its documentation catalog entry for %q", tool.Name)
		}
		wantSchema, err := json.Marshal(descriptor.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		gotSchema, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		if string(gotSchema) != string(wantSchema) {
			t.Fatalf("registered MCP input schema differs from its documentation catalog entry for %q", tool.Name)
		}
	}
	for _, tool := range catalog {
		if _, ok := registered[tool.Name]; !ok {
			t.Fatalf("documented MCP tool %q is not registered", tool.Name)
		}
	}
	callResponse := callMCP(t, handler, sessionID, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"browser_list_agents","arguments":{}}}`)
	if callResponse.Code != http.StatusOK || !bytes.Contains(callResponse.Body.Bytes(), []byte(`"agent-1"`)) {
		t.Fatalf("list agents response = %d, body = %s", callResponse.Code, callResponse.Body.String())
	}
	actionResponse := callMCP(t, handler, sessionID, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"browser_execute_action","arguments":{"agent_id":"agent-1","tab_id":21,"action":"page.info"}}}`)
	if actionResponse.Code != http.StatusOK || !bytes.Contains(actionResponse.Body.Bytes(), []byte(`"Example"`)) {
		t.Fatalf("execute action response = %d, body = %s", actionResponse.Code, actionResponse.Body.String())
	}
	if controller.actionRequest.Action.Type != "page.info" || controller.actionRequest.Target.TabID != 21 || controller.actionRequest.TimeoutMS != 60000 {
		t.Fatalf("unexpected browser action request: %#v", controller.actionRequest)
	}
}

func TestScreenshotBecomesMCPImageContent(t *testing.T) {
	result := sdk.BrowserActionResult{Type: "page.screenshot", Success: true, Data: map[string]any{"data_url": "data:image/png;base64,AQID", "format": "png"}}
	content, sanitized := actionContent(result)
	if len(content.Content) != 2 {
		t.Fatalf("content count = %d, want text and image", len(content.Content))
	}
	if _, exists := sanitized.Data["data_url"]; exists {
		t.Fatal("structured screenshot output still contains the data URL")
	}
	if sanitized.Data["image_content"] != true {
		t.Fatalf("image marker = %#v", sanitized.Data["image_content"])
	}
	encoded, err := json.Marshal(content.Content[1])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(encoded, []byte(`"mimeType":"image/png"`)) || !bytes.Contains(encoded, []byte(`"data":"AQID"`)) {
		t.Fatalf("unexpected MCP image content: %s", encoded)
	}
}

func callMCP(t *testing.T, handler http.Handler, sessionID, payload string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(payload))
	request.Header.Set("Authorization", "Bearer "+testToken)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	if sessionID != "" {
		request.Header.Set("Mcp-Session-Id", sessionID)
		request.Header.Set("Mcp-Protocol-Version", "2025-11-25")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func callConsoleMCP(t *testing.T, handler *Handler, sessionID, payload string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/mcp/debug", bytes.NewBufferString(payload))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	if sessionID != "" {
		request.Header.Set("Mcp-Session-Id", sessionID)
		request.Header.Set("Mcp-Protocol-Version", "2025-11-25")
	}
	response := httptest.NewRecorder()
	handler.ServeConsoleHTTP(response, request)
	return response
}
