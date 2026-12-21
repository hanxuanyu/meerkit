package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hanxuanyu/meerkit/sdk"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"meerkit/internal/browser"
)

const (
	defaultActionTimeout = time.Minute
	minimumActionTimeout = time.Second
	maximumActionTimeout = 5 * time.Minute
	requestBodyLimit     = 2 << 20
)

type BrowserController interface {
	Agents() []browser.AgentInfo
	Targets(context.Context, string) (sdk.BrowserTargets, error)
	ExecuteAction(context.Context, sdk.BrowserActionRequest) (sdk.BrowserActionResult, error)
	SelectorCandidates(context.Context, sdk.BrowserSelectorCandidatesRequest) (sdk.BrowserSelectorCandidates, error)
	StartNetworkCapture(context.Context, sdk.BrowserNetworkStartRequest) (sdk.BrowserNetworkSession, error)
	StopNetworkCapture(context.Context, string) (sdk.BrowserNetworkStopResult, error)
	Captures() []sdk.BrowserNetworkSession
}

type Options struct {
	ValidateToken func(context.Context, string) error
	Version       string
	Logger        *slog.Logger
}

// ToolDescriptor is the public documentation for one MCP tool. The same
// descriptors are used when registering the MCP server and when exposing the
// authenticated console documentation endpoint.
type ToolDescriptor struct {
	Name        string         `json:"name"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	ReadOnly    bool           `json:"read_only"`
	Destructive bool           `json:"destructive"`
	InputSchema map[string]any `json:"input_schema,omitempty"`
}

func ToolCatalog() []ToolDescriptor {
	actions := browser.BrowserActionCatalog().Actions
	actionTypes := make([]string, 0, len(actions))
	for _, action := range actions {
		actionTypes = append(actionTypes, action.Type)
	}
	sort.Strings(actionTypes)
	return []ToolDescriptor{
		{
			Name: "browser_list_agents", Title: "列出浏览器执行节点",
			Description: "列出当前连接到 Meerkit 的 Chrome 浏览器执行节点，包括节点名称、扩展版本、能力和心跳时间。",
			ReadOnly:    true,
			InputSchema: objectSchema(nil),
		},
		{
			Name: "browser_list_targets", Title: "列出浏览器窗口和标签页",
			Description: "列出指定执行节点的浏览器窗口、标签页和标签组。省略 agent_id 时使用 Meerkit 选择的默认执行节点。",
			ReadOnly:    true,
			InputSchema: objectSchema(map[string]any{
				"agent_id": map[string]any{"type": "string", "description": "浏览器执行节点 ID，可省略以使用默认节点"},
			}),
		},
		{
			Name: "browser_list_actions", Title: "查询浏览器操作目录",
			Description: "查询浏览器原子操作目录，包括操作目标、参数、副作用和结果类型。可按分类或关键词筛选。",
			ReadOnly:    true,
			InputSchema: objectSchema(map[string]any{
				"category": map[string]any{"type": "string", "description": "操作分类，例如 tab、window、page、dom 或 input"},
				"query":    map[string]any{"type": "string", "description": "按操作名称、说明或分类进行不区分大小写的搜索"},
			}),
		},
		{
			Name: "browser_execute_action", Title: "执行浏览器原子操作",
			Description: "执行浏览器操作目录中的一个原子操作。调用前可使用 browser_list_actions 查询参数说明，并使用 browser_list_targets 查询目标 ID。Meerkit 会校验目标和操作参数。",
			Destructive: true,
			InputSchema: executeActionInputSchema(actionTypes),
		},
		{
			Name: "browser_find_selectors", Title: "查找页面元素选择器",
			Description: "在指定浏览器标签页中，根据 CSS 查询或自然语言描述查找元素，并返回有界的 CSS Selector 候选。",
			ReadOnly:    true,
			InputSchema: objectSchemaRequired(map[string]any{
				"agent_id":  map[string]any{"type": "string", "description": "浏览器执行节点 ID，可省略以使用默认节点"},
				"window_id": map[string]any{"type": "integer", "minimum": 0, "description": "目标窗口 ID，可省略"},
				"tab_id":    map[string]any{"type": "integer", "minimum": 0, "description": "目标标签页 ID"},
				"queries":   map[string]any{"type": "array", "minItems": 1, "items": map[string]any{"type": "string"}, "description": "CSS 查询或自然语言元素描述"},
				"limit":     map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "description": "最大候选数量，范围为 1 到 200"},
			}, "tab_id", "queries"),
		},
		{
			Name: "browser_start_network_capture", Title: "开始网络捕获",
			Description: "为指定浏览器标签页启动有界网络捕获。MCP 仅跟踪自己创建的捕获，并且只允许停止自己拥有的会话。",
			InputSchema: objectSchemaRequired(map[string]any{
				"agent_id":  map[string]any{"type": "string", "description": "浏览器执行节点 ID，可省略以使用默认节点"},
				"window_id": map[string]any{"type": "integer", "minimum": 0, "description": "目标窗口 ID，可省略"},
				"tab_id":    map[string]any{"type": "integer", "minimum": 0, "description": "目标标签页 ID"},
				"rules": map[string]any{
					"type": "array", "description": "网络捕获筛选规则，可省略以捕获默认请求",
					"items": map[string]any{
						"type": "object", "additionalProperties": false,
						"properties": map[string]any{
							"id":             map[string]any{"type": "string", "description": "规则标识"},
							"url_contains":   map[string]any{"type": "string", "description": "仅捕获 URL 包含此文本的请求"},
							"resource_type":  map[string]any{"type": "string", "description": "Chrome 资源类型，例如 document、script、xhr 或 fetch"},
							"max_body_bytes": map[string]any{"type": "integer", "minimum": 0, "description": "单个请求或响应正文的最大采集字节数"},
						},
					},
				},
				"disable_cache": map[string]any{"type": "boolean", "default": false, "description": "捕获期间是否禁用浏览器缓存"},
			}, "tab_id"),
		},
		{
			Name: "browser_list_network_captures", Title: "列出网络捕获会话",
			Description: "列出当前 MCP 会话创建且仍活动的网络捕获。",
			ReadOnly:    true,
			InputSchema: objectSchema(nil),
		},
		{
			Name: "browser_stop_network_capture", Title: "停止网络捕获",
			Description: "停止由当前 MCP 会话创建的网络捕获，并返回采集到的请求和响应事件。",
			InputSchema: objectSchemaRequired(map[string]any{
				"capture_id": map[string]any{"type": "string", "description": "browser_start_network_capture 返回的会话 ID"},
			}, "capture_id"),
		},
	}
}

func objectSchema(properties map[string]any) map[string]any {
	if properties == nil {
		properties = map[string]any{}
	}
	return map[string]any{"type": "object", "additionalProperties": false, "properties": properties}
}

func objectSchemaRequired(properties map[string]any, required ...string) map[string]any {
	schema := objectSchema(properties)
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func toolDescriptor(name string) ToolDescriptor {
	for _, descriptor := range ToolCatalog() {
		if descriptor.Name == name {
			return descriptor
		}
	}
	return ToolDescriptor{Name: name}
}

func mcpTool(descriptor ToolDescriptor) *mcp.Tool {
	annotations := modifyingAnnotations(descriptor.Title, descriptor.Destructive)
	if descriptor.ReadOnly {
		annotations = readOnlyAnnotations(descriptor.Title)
	}
	tool := &mcp.Tool{Name: descriptor.Name, Title: descriptor.Title, Description: descriptor.Description, Annotations: annotations}
	if descriptor.InputSchema != nil {
		tool.InputSchema = descriptor.InputSchema
	}
	return tool
}

type service struct {
	browser       BrowserController
	ownedCaptures sync.Map
}

// Handler serves the public token-authenticated endpoint and the console transport.
type Handler struct {
	public  http.Handler
	console http.Handler
}

func (h *Handler) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	h.public.ServeHTTP(writer, request)
}

// ServeConsoleHTTP must only be mounted behind administrator session and CSRF
// validation. Its MCP sessions are isolated from the public Bearer endpoint.
func (h *Handler) ServeConsoleHTTP(writer http.ResponseWriter, request *http.Request) {
	h.console.ServeHTTP(writer, request)
}

func New(controller BrowserController, options Options) (*Handler, error) {
	if controller == nil {
		return nil, errors.New("MCP browser controller is required")
	}
	if options.ValidateToken == nil {
		return nil, errors.New("MCP token validator is required")
	}
	newTransport := func() http.Handler {
		server := newMCPServer(controller, options)
		streamable := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{
			JSONResponse:   true,
			Logger:         options.Logger,
			SessionTimeout: 30 * time.Minute,
		})
		withoutWriteDeadline := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			_ = http.NewResponseController(writer).SetWriteDeadline(time.Time{})
			streamable.ServeHTTP(writer, request)
		})
		return http.MaxBytesHandler(withoutWriteDeadline, requestBodyLimit)
	}
	return &Handler{public: bearerAuth(options.ValidateToken, newTransport()), console: newTransport()}, nil
}

func newMCPServer(controller BrowserController, options Options) *mcp.Server {
	version := strings.TrimSpace(options.Version)
	if version == "" {
		version = "dev"
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "meerkit-browser", Version: version}, &mcp.ServerOptions{
		Instructions: "执行浏览器操作前，先使用 browser_list_agents 查询在线节点，并使用 browser_list_targets 查询窗口和标签页。参数不明确时使用 browser_list_actions 查询操作说明。浏览器操作会影响用户当前连接的 Chrome，部分操作可能修改页面或浏览器数据。",
		Logger:       options.Logger,
	})
	svc := &service{browser: controller}
	mcp.AddTool(server, mcpTool(toolDescriptor("browser_list_agents")), svc.listAgents)
	mcp.AddTool(server, mcpTool(toolDescriptor("browser_list_targets")), svc.listTargets)
	mcp.AddTool(server, mcpTool(toolDescriptor("browser_list_actions")), svc.listActions)
	mcp.AddTool(server, mcpTool(toolDescriptor("browser_execute_action")), svc.executeAction)
	mcp.AddTool(server, mcpTool(toolDescriptor("browser_find_selectors")), svc.findSelectors)
	mcp.AddTool(server, mcpTool(toolDescriptor("browser_start_network_capture")), svc.startNetworkCapture)
	mcp.AddTool(server, mcpTool(toolDescriptor("browser_list_network_captures")), svc.listNetworkCaptures)
	mcp.AddTool(server, mcpTool(toolDescriptor("browser_stop_network_capture")), svc.stopNetworkCapture)
	return server
}

type listAgentsInput struct{}
type listAgentsOutput struct {
	Agents []browser.AgentInfo `json:"agents"`
}

func (s *service) listAgents(context.Context, *mcp.CallToolRequest, listAgentsInput) (*mcp.CallToolResult, listAgentsOutput, error) {
	agents := s.browser.Agents()
	if agents == nil {
		agents = []browser.AgentInfo{}
	}
	return nil, listAgentsOutput{Agents: agents}, nil
}

type listTargetsInput struct {
	AgentID string `json:"agent_id,omitempty" jsonschema:"浏览器执行节点 ID，可省略以使用默认节点"`
}
type listTargetsOutput struct {
	Targets sdk.BrowserTargets `json:"targets"`
}

func (s *service) listTargets(ctx context.Context, _ *mcp.CallToolRequest, input listTargetsInput) (*mcp.CallToolResult, listTargetsOutput, error) {
	callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	targets, err := s.browser.Targets(callCtx, input.AgentID)
	return nil, listTargetsOutput{Targets: targets}, err
}

type listActionsInput struct {
	Category string `json:"category,omitempty" jsonschema:"操作分类，例如 tab、window、page、dom、input、cookie、storage 或 runtime"`
	Query    string `json:"query,omitempty" jsonschema:"按操作类型、名称、说明或分类进行不区分大小写的搜索"`
}
type listActionsOutput struct {
	Actions []browser.ActionDefinition `json:"actions"`
}

func (s *service) listActions(_ context.Context, _ *mcp.CallToolRequest, input listActionsInput) (*mcp.CallToolResult, listActionsOutput, error) {
	catalog := browser.BrowserActionCatalog()
	category := strings.TrimSpace(input.Category)
	query := strings.ToLower(strings.TrimSpace(input.Query))
	actions := make([]browser.ActionDefinition, 0, len(catalog.Actions))
	for _, action := range catalog.Actions {
		if category != "" && action.Category != category {
			continue
		}
		haystack := strings.ToLower(strings.Join([]string{action.Type, action.Label, action.Description, action.Category, action.CategoryLabel}, " "))
		if query != "" && !strings.Contains(haystack, query) {
			continue
		}
		actions = append(actions, action)
	}
	return nil, listActionsOutput{Actions: actions}, nil
}

type executeActionInput struct {
	AgentID  string         `json:"agent_id,omitempty"`
	WindowID int            `json:"window_id,omitempty"`
	TabID    int            `json:"tab_id,omitempty"`
	Action   string         `json:"action"`
	Params   map[string]any `json:"params,omitempty"`
	Timeout  int            `json:"timeout_ms,omitempty"`
}

func executeActionInputSchema(actionTypes []string) map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"action"},
		"properties": map[string]any{
			"agent_id":   map[string]any{"type": "string", "description": "浏览器执行节点 ID，可省略以使用默认节点"},
			"window_id":  map[string]any{"type": "integer", "minimum": 0, "description": "目标窗口 ID，具体要求取决于操作类型"},
			"tab_id":     map[string]any{"type": "integer", "minimum": 0, "description": "目标标签页 ID，具体要求取决于操作类型"},
			"action":     map[string]any{"type": "string", "enum": actionTypes, "description": "浏览器原子操作类型"},
			"params":     map[string]any{"type": "object", "additionalProperties": true, "description": "操作参数，请参阅 browser_list_actions 返回的定义"},
			"timeout_ms": map[string]any{"type": "integer", "minimum": 1000, "maximum": 300000, "default": 60000, "description": "操作总超时时间，单位毫秒"},
		},
	}
}

func (s *service) executeAction(ctx context.Context, _ *mcp.CallToolRequest, input executeActionInput) (*mcp.CallToolResult, sdk.BrowserActionResult, error) {
	timeout := normalizedActionTimeout(input.Timeout)
	callCtx, cancel := context.WithTimeout(ctx, timeout+5*time.Second)
	defer cancel()
	result, err := s.browser.ExecuteAction(callCtx, sdk.BrowserActionRequest{
		Target:    sdk.BrowserTarget{AgentID: input.AgentID, WindowID: input.WindowID, TabID: input.TabID},
		TimeoutMS: int(timeout.Milliseconds()),
		Action:    sdk.BrowserAction{Type: input.Action, Params: input.Params},
	})
	if err != nil {
		return nil, sdk.BrowserActionResult{}, err
	}
	callResult, sanitized := actionContent(result)
	return callResult, sanitized, nil
}

type findSelectorsInput struct {
	AgentID  string   `json:"agent_id,omitempty" jsonschema:"浏览器执行节点 ID，可省略以使用默认节点"`
	WindowID int      `json:"window_id,omitempty" jsonschema:"包含目标标签页的窗口 ID"`
	TabID    int      `json:"tab_id" jsonschema:"目标浏览器标签页 ID"`
	Queries  []string `json:"queries" jsonschema:"需要查找的元素描述，可填写 CSS 查询或自然语言描述"`
	Limit    int      `json:"limit,omitempty" jsonschema:"所有查询合计的候选数量上限，最大为 200"`
}

func (s *service) findSelectors(ctx context.Context, _ *mcp.CallToolRequest, input findSelectorsInput) (*mcp.CallToolResult, sdk.BrowserSelectorCandidates, error) {
	callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	result, err := s.browser.SelectorCandidates(callCtx, sdk.BrowserSelectorCandidatesRequest{
		Target:  sdk.BrowserTarget{AgentID: input.AgentID, WindowID: input.WindowID, TabID: input.TabID},
		Queries: input.Queries,
		Limit:   input.Limit,
	})
	return nil, result, err
}

type startNetworkCaptureInput struct {
	AgentID      string                          `json:"agent_id,omitempty" jsonschema:"浏览器执行节点 ID，可省略以使用默认节点"`
	WindowID     int                             `json:"window_id,omitempty" jsonschema:"包含目标标签页的窗口 ID"`
	TabID        int                             `json:"tab_id" jsonschema:"目标浏览器标签页 ID"`
	Rules        []sdk.BrowserNetworkCaptureRule `json:"rules,omitempty" jsonschema:"网络捕获筛选规则，可省略以捕获默认请求并限制正文大小"`
	DisableCache bool                            `json:"disable_cache,omitempty" jsonschema:"捕获期间是否临时禁用浏览器缓存"`
}

func (s *service) startNetworkCapture(ctx context.Context, _ *mcp.CallToolRequest, input startNetworkCaptureInput) (*mcp.CallToolResult, sdk.BrowserNetworkSession, error) {
	rules := input.Rules
	if len(rules) == 0 {
		rules = []sdk.BrowserNetworkCaptureRule{{ID: "mcp", MaxBodyBytes: 256 << 10}}
	}
	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	session, err := s.browser.StartNetworkCapture(callCtx, sdk.BrowserNetworkStartRequest{
		Target:       sdk.BrowserTarget{AgentID: input.AgentID, WindowID: input.WindowID, TabID: input.TabID},
		Rules:        rules,
		DisableCache: input.DisableCache,
	})
	if err == nil {
		s.ownedCaptures.Store(session.ID, struct{}{})
	}
	return nil, session, err
}

type listNetworkCapturesInput struct{}
type listNetworkCapturesOutput struct {
	Captures []sdk.BrowserNetworkSession `json:"captures"`
}

func (s *service) listNetworkCaptures(context.Context, *mcp.CallToolRequest, listNetworkCapturesInput) (*mcp.CallToolResult, listNetworkCapturesOutput, error) {
	owned := make([]sdk.BrowserNetworkSession, 0)
	active := make(map[string]struct{})
	for _, capture := range s.browser.Captures() {
		active[capture.ID] = struct{}{}
		if _, ok := s.ownedCaptures.Load(capture.ID); ok {
			owned = append(owned, capture)
		}
	}
	s.ownedCaptures.Range(func(key, _ any) bool {
		if _, ok := active[key.(string)]; !ok {
			s.ownedCaptures.Delete(key)
		}
		return true
	})
	sort.Slice(owned, func(i, j int) bool { return owned[i].StartedAt < owned[j].StartedAt })
	return nil, listNetworkCapturesOutput{Captures: owned}, nil
}

type stopNetworkCaptureInput struct {
	CaptureID string `json:"capture_id" jsonschema:"browser_start_network_capture 返回的网络捕获会话 ID"`
}

func (s *service) stopNetworkCapture(ctx context.Context, _ *mcp.CallToolRequest, input stopNetworkCaptureInput) (*mcp.CallToolResult, sdk.BrowserNetworkStopResult, error) {
	if _, ok := s.ownedCaptures.Load(input.CaptureID); !ok {
		return nil, sdk.BrowserNetworkStopResult{}, errors.New("network capture is not owned by this MCP server")
	}
	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	result, err := s.browser.StopNetworkCapture(callCtx, input.CaptureID)
	if err == nil {
		s.ownedCaptures.Delete(input.CaptureID)
	}
	return nil, result, err
}

func normalizedActionTimeout(milliseconds int) time.Duration {
	if milliseconds <= 0 {
		return defaultActionTimeout
	}
	timeout := time.Duration(milliseconds) * time.Millisecond
	if timeout < minimumActionTimeout {
		return minimumActionTimeout
	}
	if timeout > maximumActionTimeout {
		return maximumActionTimeout
	}
	return timeout
}

func actionContent(result sdk.BrowserActionResult) (*mcp.CallToolResult, sdk.BrowserActionResult) {
	sanitized := result
	contents := []mcp.Content{}
	if result.Type == "page.screenshot" {
		if dataURL, ok := result.Data["data_url"].(string); ok {
			mimeType, imageData, err := decodeDataURL(dataURL)
			if err == nil {
				sanitized.Data = make(map[string]any, len(result.Data))
				for key, value := range result.Data {
					if key != "data_url" {
						sanitized.Data[key] = value
					}
				}
				sanitized.Data["image_content"] = true
				contents = append(contents, &mcp.ImageContent{Data: imageData, MIMEType: mimeType})
			}
		}
	}
	serialized, _ := json.Marshal(sanitized)
	contents = append([]mcp.Content{&mcp.TextContent{Text: string(serialized)}}, contents...)
	return &mcp.CallToolResult{Content: contents, IsError: !result.Success}, sanitized
}

func decodeDataURL(value string) (string, []byte, error) {
	prefix, encoded, ok := strings.Cut(value, ",")
	if !ok || !strings.HasPrefix(prefix, "data:image/") || !strings.HasSuffix(prefix, ";base64") {
		return "", nil, errors.New("invalid screenshot data URL")
	}
	mimeType := strings.TrimSuffix(strings.TrimPrefix(prefix, "data:"), ";base64")
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", nil, fmt.Errorf("decode screenshot: %w", err)
	}
	return mimeType, data, nil
}

func bearerAuth(validate func(context.Context, string) error, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		parts := strings.Fields(request.Header.Get("Authorization"))
		valid := len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") && validate(request.Context(), parts[1]) == nil
		if !valid {
			writer.Header().Set("WWW-Authenticate", `Bearer realm="meerkit-mcp"`)
			http.Error(writer, "authentication required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(writer, request)
	})
}

func readOnlyAnnotations(title string) *mcp.ToolAnnotations {
	openWorld := true
	return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true, OpenWorldHint: &openWorld}
}

func modifyingAnnotations(title string, destructive bool) *mcp.ToolAnnotations {
	openWorld := true
	return &mcp.ToolAnnotations{Title: title, DestructiveHint: &destructive, OpenWorldHint: &openWorld}
}
