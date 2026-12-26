// Package mcptest connects opt-in plugin tests to the Meerkit browser tools.
package mcptest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hanxuanyu/meerkit/sdk"
)

func Live(t *testing.T, accountEnv, key string, newModule func(sdk.BrowserClient) sdk.Module) {
	t.Helper()
	endpoint, account := os.Getenv("MEERKIT_TEST_MCP_URL"), os.Getenv(accountEnv)
	if endpoint == "" || account == "" {
		t.Skipf("set MEERKIT_TEST_MCP_URL and %s to test a connected browser", accountEnv)
	}
	client := New(endpoint, os.Getenv("MEERKIT_TEST_MCP_TOKEN"), &http.Client{Timeout: 90 * time.Second})
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	if err := client.RPC(ctx, "initialize", map[string]any{
		"protocolVersion": "2025-03-26", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "meerkit-social-media-live-test", "version": "1"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	defer client.CloseSession()
	if err := client.RPC(ctx, "notifications/initialized", nil, nil); err != nil {
		t.Fatal(err)
	}
	input := map[string]any{key: account, "agent_id": os.Getenv("MEERKIT_TEST_BROWSER_AGENT_ID")}
	if mode := os.Getenv("MEERKIT_TEST_CAPTURE_MODE"); mode != "" {
		input["capture_mode"] = mode
	}
	if verify := os.Getenv("MEERKIT_TEST_VERIFY_LOGIN"); verify != "" {
		input["verify_login"] = verify == "true"
	}
	module := newModule(client)
	config, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := module.Execute(ctx, config)
	if err != nil || !observation.Success {
		t.Fatalf("live collection failed: %s %s (%v)", observation.ErrorCode, observation.ErrorMessage, err)
	}
	encoded, _ := json.Marshal(observation.Result)
	t.Logf("live profile result %s", encoded)
}

// This test-only adapter translates the SDK browser interface into MCP tools.
// Production plugins receive the browser bridge directly from the host.
func New(endpoint, token string, client *http.Client) *Browser {
	return &Browser{endpoint: endpoint, token: token, client: client}
}

type Browser struct {
	endpoint, token, session string
	sequence                 int
	client                   *http.Client
}

func (c *Browser) RPC(ctx context.Context, method string, params, output any) error {
	c.sequence++
	message := map[string]any{"jsonrpc": "2.0", "method": method}
	if !strings.HasPrefix(method, "notifications/") {
		message["id"] = c.sequence
	}
	if params != nil {
		message["params"] = params
	}
	body, err := json.Marshal(message)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	c.headers(req)
	response, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("MCP HTTP %d", response.StatusCode)
	}
	if session := response.Header.Get("Mcp-Session-Id"); session != "" {
		c.session = session
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 1024*1024+1))
	if err != nil {
		return err
	}
	if len(data) > 1024*1024 {
		return fmt.Errorf("MCP response too large")
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if strings.Contains(response.Header.Get("Content-Type"), "text/event-stream") {
		scanner := bufio.NewScanner(bytes.NewReader(data))
		scanner.Buffer(make([]byte, 4096), 1024*1024)
		var parts []string
		for scanner.Scan() {
			if strings.HasPrefix(scanner.Text(), "data:") {
				parts = append(parts, strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "data:")))
			}
		}
		if err := scanner.Err(); err != nil {
			return err
		}
		data = []byte(strings.Join(parts, "\n"))
	}
	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return err
	}
	if envelope.Error != nil {
		return fmt.Errorf("MCP %d: %s", envelope.Error.Code, envelope.Error.Message)
	}
	if output == nil {
		return nil
	}
	return json.Unmarshal(envelope.Result, output)
}
func (c *Browser) headers(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if c.token != "" {
		token := c.token
		if !strings.HasPrefix(strings.ToLower(token), "bearer ") {
			token = "Bearer " + token
		}
		req.Header.Set("Authorization", token)
	}
	if c.session != "" {
		req.Header.Set("Mcp-Session-Id", c.session)
		req.Header.Set("MCP-Protocol-Version", "2025-03-26")
	}
}
func (c *Browser) CloseSession() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.endpoint, nil)
	if err != nil {
		return
	}
	c.headers(req)
	if response, err := c.client.Do(req); err == nil {
		response.Body.Close()
	}
}
func (c *Browser) tool(ctx context.Context, name string, args map[string]any, output any) error {
	var result struct {
		Structured json.RawMessage `json:"structuredContent"`
		IsError    bool            `json:"isError"`
		Content    []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := c.RPC(ctx, "tools/call", map[string]any{"name": name, "arguments": args}, &result); err != nil {
		return err
	}
	if result.IsError && len(result.Structured) == 0 {
		message := "MCP tool failed"
		if len(result.Content) > 0 {
			message = result.Content[0].Text
		}
		return fmt.Errorf("%s: %s", name, message)
	}
	if len(result.Structured) == 0 {
		return fmt.Errorf("%s returned no structured content", name)
	}
	return json.Unmarshal(result.Structured, output)
}
func (c *Browser) ListTargets(ctx context.Context, agent string) (sdk.BrowserTargets, error) {
	var result struct {
		Targets sdk.BrowserTargets `json:"targets"`
	}
	err := c.tool(ctx, "browser_list_targets", map[string]any{"agent_id": agent}, &result)
	return result.Targets, err
}
func (c *Browser) ExecuteAction(ctx context.Context, req sdk.BrowserActionRequest) (sdk.BrowserActionResult, error) {
	var result sdk.BrowserActionResult
	args := map[string]any{"agent_id": req.Target.AgentID, "window_id": req.Target.WindowID, "tab_id": req.Target.TabID, "action": req.Action.Type, "timeout_ms": req.TimeoutMS}
	if req.Action.Params != nil {
		args["params"] = req.Action.Params
	}
	err := c.tool(ctx, "browser_execute_action", args, &result)
	return result, err
}
func (c *Browser) StartNetworkCapture(context.Context, sdk.BrowserNetworkStartRequest) (sdk.BrowserCapture, error) {
	return nil, fmt.Errorf("network capture is unavailable in DOM-only live tests")
}
