package monitor

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/hanxuanyu/meerkit/sdk"
)

const (
	resultSchemaVersion = "1"
	defaultTimeout      = 5
	defaultActuatorPath = "/actuator"
	defaultExpected     = "UP"
	defaultQuorum       = 50
	maxResponseBytes    = 256 * 1024
)

var healthEndpoints = []string{"health", "health/readiness", "health/liveness"}
var clusterPolicies = []string{"all", "any", "quorum"}

const (
	probeHealthy            = "healthy"
	probeUnhealthy          = "unhealthy"
	probeUnreachable        = "unreachable"
	probeInvalidResponse    = "invalid_response"
	availabilityAvailable   = "available"
	availabilityUnavailable = "unavailable"
)

type moduleMode string

const (
	singleMode  moduleMode = "single"
	clusterMode moduleMode = "cluster"
)

type Module struct {
	HTTPClient *http.Client
	Logger     *slog.Logger
	Mode       moduleMode
}

// New keeps the original constructor as a single-node module for callers that
// used the package before the two monitor types were introduced.
func New() *Module { return NewSingle() }

func NewSingle() *Module { return &Module{Mode: singleMode} }

func NewCluster() *Module { return &Module{Mode: clusterMode} }

func (m *Module) Descriptor() sdk.ModuleDescriptor {
	mode := m.mode()
	properties := commonProperties()
	parameters := commonParameters()
	moduleType, moduleName, moduleDescription := "springboot-actuator-single", "Spring Boot Actuator 单节点", "探测单个 Spring Boot 服务的 Actuator 健康接口。"
	listFields := []string{"service_address", "health_endpoint"}
	required := []string{"service_address"}
	if mode == clusterMode {
		moduleType, moduleName, moduleDescription = "springboot-actuator-cluster", "Spring Boot Actuator 集群", "并发探测 Spring Boot 服务集群的 Actuator 健康接口并聚合结果。"
		properties["service_cluster"] = map[string]any{"type": "string", "maxLength": 32768, "minLength": 1}
		properties["cluster_policy"] = map[string]any{"type": "string", "enum": clusterPolicies, "default": "all"}
		properties["quorum_percent"] = map[string]any{"type": "integer", "default": defaultQuorum, "minimum": 1, "maximum": 100}
		parameters = append([]sdk.ParameterDescriptor{{Key: "service_cluster", Label: "服务集群", Type: sdk.ParameterText, FullWidth: true, Rows: 5, Required: true, Order: 10, Placeholder: "http://10.0.0.11:8080\nhttp://10.0.0.12:8080", Description: "每行填写一个节点基础地址。至少填写一个节点。"}}, parameters...)
		parameters = append(parameters, sdk.ParameterDescriptor{Key: "cluster_policy", Label: "集群判定策略", Type: sdk.ParameterList, Default: "all", Order: 60, Options: []sdk.ParameterOption{{Value: "all", Label: "全部节点健康"}, {Value: "any", Label: "任一节点健康"}, {Value: "quorum", Label: "按健康比例"}}})
		parameters = append(parameters, sdk.ParameterDescriptor{Key: "quorum_percent", Label: "健康比例阈值", Type: sdk.ParameterInteger, Default: defaultQuorum, Minimum: sdk.Float64(1), Maximum: sdk.Float64(100), Unit: "%", Order: 70, VisibleWhen: []sdk.ParameterCondition{{Field: "cluster_policy", Operator: "equals", Value: "quorum"}}})
		required = []string{"service_cluster"}
		listFields = []string{"service_cluster", "health_endpoint", "cluster_policy"}
	} else {
		properties["service_address"] = map[string]any{"type": "string", "format": "uri", "minLength": 1}
		parameters = append([]sdk.ParameterDescriptor{{Key: "service_address", Label: "服务地址", Type: sdk.ParameterURL, Required: true, Order: 10, Placeholder: "https://api.example.com", Description: "填写应用基础地址，插件会自动访问其 Actuator 健康接口。"}}, parameters...)
	}
	fields := resultFields(mode)
	resultSetKey, resultSetLabel := "health", "Actuator 健康"
	resultProperties := singleResultProperties()
	if mode == clusterMode {
		resultSetKey, resultSetLabel = "cluster", "Actuator 集群健康"
		resultProperties = clusterResultProperties()
	}
	return sdk.ModuleDescriptor{
		Type: moduleType, Version: "1", ConfigVersion: "1", ResultSchemaVersion: resultSchemaVersion,
		Name: moduleName, Description: moduleDescription,
		ListSummary:  &sdk.ModuleListSummaryDescriptor{Fields: listFields, Separator: " "},
		ConfigSchema: map[string]any{"type": "object", "required": required, "properties": properties},
		Parameters:   parameters,
		ResultSchema: map[string]any{"type": "object", "properties": resultProperties},
		Fields:       legacyFields(fields),
		ResultSets:   []sdk.ResultSetDescriptor{{Key: resultSetKey, Label: resultSetLabel, Description: "Spring Boot Actuator 健康探测结果。", Fields: fields}},
	}
}

func (m *Module) mode() moduleMode {
	if m.Mode == clusterMode {
		return clusterMode
	}
	return singleMode
}

func commonProperties() map[string]any {
	return map[string]any{
		"actuator_path":        map[string]any{"type": "string", "default": defaultActuatorPath},
		"health_endpoint":      map[string]any{"type": "string", "enum": healthEndpoints, "default": "health"},
		"expected_status":      map[string]any{"type": "string", "enum": []string{"UP", "DOWN", "OUT_OF_SERVICE", "UNKNOWN"}, "default": defaultExpected},
		"timeout_seconds":      map[string]any{"type": "integer", "default": defaultTimeout, "minimum": 1, "maximum": 60},
		"headers":              map[string]any{"type": "object"},
		"username":             map[string]any{"type": "string"},
		"password":             map[string]any{"type": "string"},
		"bearer_token":         map[string]any{"type": "string"},
		"verify_tls":           map[string]any{"type": "boolean", "default": true},
		"include_details":      map[string]any{"type": "boolean", "default": true},
		"include_raw_response": map[string]any{"type": "boolean", "default": true},
	}
}

func commonParameters() []sdk.ParameterDescriptor {
	return []sdk.ParameterDescriptor{
		{Key: "actuator_path", Label: "Actuator 根路径", Type: sdk.ParameterString, Default: defaultActuatorPath, Order: 30, Placeholder: "/actuator"},
		{Key: "health_endpoint", Label: "健康接口", Type: sdk.ParameterList, Default: "health", Order: 40, Options: []sdk.ParameterOption{{Value: "health", Label: "health（总体健康）"}, {Value: "health/readiness", Label: "health/readiness（就绪）"}, {Value: "health/liveness", Label: "health/liveness（存活）"}}},
		{Key: "expected_status", Label: "期望状态", Type: sdk.ParameterList, Default: defaultExpected, Order: 50, Options: []sdk.ParameterOption{{Value: "UP", Label: "UP"}, {Value: "DOWN", Label: "DOWN"}, {Value: "OUT_OF_SERVICE", Label: "OUT_OF_SERVICE"}, {Value: "UNKNOWN", Label: "UNKNOWN"}}},
		{Key: "timeout_seconds", Label: "请求超时", Type: sdk.ParameterDuration, Default: defaultTimeout, Minimum: sdk.Float64(1), Maximum: sdk.Float64(60), Unit: "秒", Order: 80},
		{Key: "headers", Label: "请求头", Type: sdk.ParameterMap, FullWidth: true, Order: 100, Description: "每行一个请求头。"},
		{Key: "username", Label: "Basic Auth 用户名", Type: sdk.ParameterString, Order: 110},
		{Key: "password", Label: "Basic Auth 密码", Type: sdk.ParameterString, Secret: true, Order: 120},
		{Key: "bearer_token", Label: "Bearer Token", Type: sdk.ParameterString, Secret: true, Order: 130},
		{Key: "verify_tls", Label: "校验 TLS 证书", Type: sdk.ParameterBoolean, Default: true, Order: 140},
		{Key: "include_details", Label: "包含健康详情", Type: sdk.ParameterBoolean, Default: true, Order: 150, Description: "将 Actuator 返回的 details 写入结果；不会写入日志。"},
		{Key: "include_raw_response", Label: "包含原始响应", Type: sdk.ParameterBoolean, Default: true, Order: 160, Description: "将响应体原文写入结果；解析后的 response_json 始终保留，便于后续按 JSON 路径取值。"},
	}
}

func singleResultProperties() map[string]any {
	return map[string]any{
		"success": map[string]any{"type": "boolean"}, "reachable": map[string]any{"type": "boolean"}, "availability_status": map[string]any{"type": "string", "enum": []string{availabilityAvailable, availabilityUnavailable}}, "probe_status": map[string]any{"type": "string", "enum": []string{probeHealthy, probeUnhealthy, probeUnreachable, probeInvalidResponse}}, "http_status": map[string]any{"type": "integer"},
		"health_status": map[string]any{"type": "string"}, "duration_ms": map[string]any{"type": "number"}, "endpoint": map[string]any{"type": "string"},
		"details": map[string]any{}, "raw_response": map[string]any{"type": "string"}, "response_json": map[string]any{}, "response_truncated": map[string]any{"type": "boolean"}, "error": map[string]any{"type": "string"},
	}
}

func clusterResultProperties() map[string]any {
	return map[string]any{
		"success": map[string]any{"type": "boolean"}, "cluster_status": map[string]any{"type": "string", "enum": []string{"healthy", "degraded", "unhealthy", "unavailable"}}, "policy": map[string]any{"type": "string"}, "expected_status": map[string]any{"type": "string"},
		"healthy_nodes": map[string]any{"type": "integer"}, "total_nodes": map[string]any{"type": "integer"}, "healthy_percent": map[string]any{"type": "number"},
		"reachable_nodes": map[string]any{"type": "integer"}, "unreachable_nodes": map[string]any{"type": "integer"}, "unhealthy_nodes": map[string]any{"type": "integer"}, "availability_percent": map[string]any{"type": "number"},
		"duration_ms": map[string]any{"type": "number"}, "nodes": map[string]any{"type": "array"},
	}
}

func singleResultFields() []sdk.ResultFieldDescriptor {
	return []sdk.ResultFieldDescriptor{
		{Name: "success", Label: "健康检查成功", Type: "boolean", Operators: []string{"is_true", "is_false", "changed"}},
		{Name: "reachable", Label: "服务可达", Type: "boolean", Operators: []string{"is_true", "is_false", "changed"}},
		{Name: "availability_status", Label: "服务可用性", Type: "string", Operators: []string{"equals", "not_equals", "changed"}},
		{Name: "probe_status", Label: "探测状态", Description: "healthy、unhealthy、unreachable 或 invalid_response。", Type: "string", Operators: []string{"equals", "not_equals", "changed"}},
		{Name: "http_status", Label: "HTTP 状态码", Type: "number", Operators: []string{"equals", "not_equals", "gt", "gte", "lt", "lte", "changed"}},
		{Name: "health_status", Label: "Actuator 状态", Type: "string", Operators: []string{"equals", "not_equals", "changed"}},
		{Name: "duration_ms", Label: "请求耗时", Type: "number", Unit: "ms", Operators: []string{"equals", "gt", "gte", "lt", "lte", "changed"}},
		{Name: "endpoint", Label: "探测地址", Type: "string", Operators: []string{"equals", "not_equals", "contains", "changed"}},
		{Name: "details", Label: "健康详情", Type: "json", Path: true, Operators: []string{"exists", "contains", "changed"}},
		{Name: "raw_response", Label: "原始响应", Type: "text", Operators: []string{"exists", "contains", "changed"}},
		{Name: "response_json", Label: "响应 JSON", Type: "json", Path: true, Operators: []string{"exists", "contains", "changed"}},
		{Name: "response_truncated", Label: "响应是否截断", Type: "boolean", Operators: []string{"is_true", "is_false", "changed"}},
		{Name: "error", Label: "错误信息", Type: "string", Operators: []string{"exists", "contains", "changed"}},
	}
}

func clusterResultFields() []sdk.ResultFieldDescriptor {
	return []sdk.ResultFieldDescriptor{
		{Name: "success", Label: "集群健康", Type: "boolean", Operators: []string{"is_true", "is_false", "changed"}},
		{Name: "cluster_status", Label: "集群状态", Type: "string", Operators: []string{"equals", "not_equals", "changed"}},
		{Name: "policy", Label: "判定策略", Type: "string", Operators: []string{"equals", "not_equals", "changed"}},
		{Name: "expected_status", Label: "期望状态", Type: "string", Operators: []string{"equals", "not_equals"}},
		{Name: "healthy_nodes", Label: "健康节点数", Type: "number", Operators: []string{"equals", "gt", "gte", "lt", "lte", "changed"}},
		{Name: "total_nodes", Label: "节点总数", Type: "number", Operators: []string{"equals", "gt", "gte", "lt", "lte", "changed"}},
		{Name: "healthy_percent", Label: "健康比例", Type: "number", Unit: "%", Operators: []string{"equals", "gt", "gte", "lt", "lte", "changed"}},
		{Name: "reachable_nodes", Label: "可达节点数", Type: "number", Operators: []string{"equals", "gt", "gte", "lt", "lte", "changed"}},
		{Name: "unreachable_nodes", Label: "不可达节点数", Type: "number", Operators: []string{"equals", "gt", "gte", "lt", "lte", "changed"}},
		{Name: "unhealthy_nodes", Label: "异常节点数", Type: "number", Operators: []string{"equals", "gt", "gte", "lt", "lte", "changed"}},
		{Name: "availability_percent", Label: "服务可用率", Type: "number", Unit: "%", Operators: []string{"equals", "gt", "gte", "lt", "lte", "changed"}},
		{Name: "duration_ms", Label: "总耗时", Type: "number", Unit: "ms", Operators: []string{"equals", "gt", "gte", "lt", "lte", "changed"}},
		{Name: "nodes", Label: "节点结果", Type: "json", Path: true, Operators: []string{"exists", "contains", "changed"}},
	}
}

func resultFields(mode moduleMode) []sdk.ResultFieldDescriptor {
	if mode == clusterMode {
		return clusterResultFields()
	}
	return singleResultFields()
}

func legacyFields(fields []sdk.ResultFieldDescriptor) []sdk.FieldDescriptor {
	result := make([]sdk.FieldDescriptor, 0, len(fields))
	for _, field := range fields {
		result = append(result, sdk.FieldDescriptor{Name: field.Name, Label: field.Label, Type: field.Type, Operators: field.Operators, Path: field.Path})
	}
	return result
}

func (m *Module) ValidateConfig(raw json.RawMessage) error {
	config, err := decodeConfig(raw, m.mode())
	if err != nil {
		return err
	}
	if len(config.Targets) == 0 {
		return errors.New("service_address or service_cluster must contain at least one URL")
	}
	if len(config.Targets) > 100 {
		return errors.New("service_cluster cannot contain more than 100 URLs")
	}
	if rawCluster, ok := configValue(raw, "service_cluster"); ok {
		if text, ok := rawCluster.(string); ok && len(text) > 32768 {
			return errors.New("service_cluster cannot exceed 32768 characters")
		}
	}
	for _, target := range config.Targets {
		if err := validateTarget(target); err != nil {
			return err
		}
	}
	if config.ActuatorPath == "" || !strings.HasPrefix(config.ActuatorPath, "/") || strings.ContainsAny(config.ActuatorPath, "?\r\n") {
		return errors.New("actuator_path must be an absolute path without query parameters")
	}
	if !contains(healthEndpoints, config.HealthEndpoint) {
		return fmt.Errorf("unsupported health_endpoint %q", config.HealthEndpoint)
	}
	if !contains(clusterPolicies, config.Policy) {
		return fmt.Errorf("unsupported cluster_policy %q", config.Policy)
	}
	if config.Quorum < 1 || config.Quorum > 100 {
		return errors.New("quorum_percent must be between 1 and 100")
	}
	if config.Timeout < 1 || config.Timeout > 60 {
		return errors.New("timeout_seconds must be between 1 and 60")
	}
	if !contains([]string{"UP", "DOWN", "OUT_OF_SERVICE", "UNKNOWN"}, config.ExpectedStatus) {
		return fmt.Errorf("unsupported expected_status %q", config.ExpectedStatus)
	}
	if config.Username == "" && config.Password != "" {
		return errors.New("username is required when password is set")
	}
	if config.Username != "" && config.BearerToken != "" {
		return errors.New("basic auth and bearer token cannot be configured together")
	}
	if err := validateHeaders(config.Headers); err != nil {
		return err
	}
	return nil
}

func (m *Module) Execute(ctx context.Context, raw json.RawMessage) (sdk.Observation, error) {
	config, err := decodeConfig(raw, m.mode())
	if err != nil {
		return failedObservation("invalid_config", err), err
	}
	if err := m.ValidateConfig(raw); err != nil {
		return failedObservation("invalid_config", err), err
	}

	started := time.Now()
	results := make([]nodeResult, len(config.Targets))
	var wait sync.WaitGroup
	for index, target := range config.Targets {
		wait.Add(1)
		go func(index int, target string) {
			defer wait.Done()
			results[index] = m.probe(ctx, target, config)
		}(index, target)
	}
	wait.Wait()

	healthy := 0
	for _, result := range results {
		if result.Success {
			healthy++
		}
	}
	if m.mode() == singleMode {
		node := results[0]
		result := nodeAsMap(node)
		sets := map[string]map[string]any{"health": clone(result)}
		if node.Success {
			return sdk.Observation{Success: true, SchemaVersion: resultSchemaVersion, Result: result, ResultSets: sets, Summary: singleSummary(config, node)}, nil
		}
		code := nodeErrorCode(node)
		return sdk.Observation{Success: false, SchemaVersion: resultSchemaVersion, Result: result, ResultSets: sets, Summary: singleSummary(config, node), ErrorCode: code, ErrorMessage: fmt.Sprintf("Actuator health check failed: %s", nodeError(node))}, nil
	}
	percent := float64(healthy) * 100 / float64(len(results))
	success := aggregate(config.Policy, healthy, len(results), config.Quorum)
	result := map[string]any{"success": success, "policy": config.Policy, "expected_status": config.ExpectedStatus, "healthy_nodes": healthy, "total_nodes": len(results), "healthy_percent": percent, "duration_ms": time.Since(started).Milliseconds(), "nodes": nodesAsAny(results)}
	reachable := 0
	unreachable := 0
	unhealthy := 0
	invalidResponses := 0
	for _, node := range results {
		if node.Reachable {
			reachable++
			if !node.Success {
				unhealthy++
			}
			if node.ProbeStatus == probeInvalidResponse {
				invalidResponses++
			}
		} else {
			unreachable++
		}
	}
	clusterStatus := clusterProbeStatus(healthy, reachable, len(results))
	result["cluster_status"] = clusterStatus
	result["reachable_nodes"] = reachable
	result["unreachable_nodes"] = unreachable
	result["unhealthy_nodes"] = unhealthy
	result["availability_percent"] = float64(reachable) * 100 / float64(len(results))
	sets := map[string]map[string]any{"cluster": clone(result)}
	if success {
		return sdk.Observation{Success: true, SchemaVersion: resultSchemaVersion, Result: result, ResultSets: sets, Summary: summary(config, healthy, len(results), percent)}, nil
	}
	code := "actuator_unhealthy"
	if reachable == 0 {
		code = "actuator_unreachable"
	} else if invalidResponses == reachable {
		code = "actuator_invalid_response"
	}
	return sdk.Observation{Success: false, SchemaVersion: resultSchemaVersion, Result: result, ResultSets: sets, Summary: summary(config, healthy, len(results), percent), ErrorCode: code, ErrorMessage: fmt.Sprintf("Actuator health check failed: %d/%d nodes healthy", healthy, len(results))}, nil
}

type config struct {
	Targets            []string
	ActuatorPath       string
	HealthEndpoint     string
	ExpectedStatus     string
	Policy             string
	Quorum             int
	Timeout            int
	Headers            map[string]string
	Username           string
	Password           string
	BearerToken        string
	VerifyTLS          bool
	IncludeDetails     bool
	IncludeRawResponse bool
}

func decodeConfig(raw json.RawMessage, mode moduleMode) (config, error) {
	var values map[string]any
	if err := json.Unmarshal(raw, &values); err != nil {
		return config{}, fmt.Errorf("invalid Spring Boot Actuator config: %w", err)
	}
	targets := []string{}
	if mode == clusterMode {
		clusterValue, clusterPresent := values["service_cluster"]
		if !clusterPresent {
			return config{}, errors.New("service_cluster is required")
		}
		cluster, err := stringSlice(clusterValue)
		if err != nil {
			return config{}, fmt.Errorf("service_cluster: %w", err)
		}
		if len(cluster) == 0 {
			return config{}, errors.New("service_cluster must contain at least one URL")
		}
		targets = cluster
	} else {
		if _, clusterPresent := values["service_cluster"]; clusterPresent {
			return config{}, errors.New("service_cluster is not supported by the single-node monitor")
		}
		address := stringValue(values, "service_address")
		if address == "" {
			return config{}, errors.New("service_address is required")
		}
		targets = append(targets, address)
	}
	path := stringValue(values, "actuator_path")
	if path == "" {
		path = defaultActuatorPath
	}
	endpoint := stringValue(values, "health_endpoint")
	if endpoint == "" {
		endpoint = "health"
	}
	expected := stringValue(values, "expected_status")
	if expected == "" {
		expected = defaultExpected
	}
	policy := stringValue(values, "cluster_policy")
	if policy == "" {
		policy = "all"
	}
	if mode == singleMode {
		policy = "all"
	}
	headers, err := stringMap(values["headers"])
	if err != nil {
		return config{}, fmt.Errorf("headers: %w", err)
	}
	return config{Targets: targets, ActuatorPath: path, HealthEndpoint: endpoint, ExpectedStatus: strings.ToUpper(expected), Policy: strings.ToLower(policy), Quorum: intValue(values, "quorum_percent", defaultQuorum), Timeout: intValue(values, "timeout_seconds", defaultTimeout), Headers: headers, Username: stringValue(values, "username"), Password: stringValue(values, "password"), BearerToken: stringValue(values, "bearer_token"), VerifyTLS: boolValue(values, "verify_tls", true), IncludeDetails: boolValue(values, "include_details", true), IncludeRawResponse: boolValue(values, "include_raw_response", true)}, nil
}

type nodeResult struct {
	Address            string
	Endpoint           string
	Success            bool
	Reachable          bool
	AvailabilityStatus string
	ProbeStatus        string
	HTTPStatus         int
	HealthStatus       string
	DurationMS         int64
	Details            any
	RawResponse        string
	ResponseJSON       any
	ResponseTruncated  bool
	Error              string
}

func (m *Module) probe(parent context.Context, target string, cfg config) nodeResult {
	endpoint, err := endpointURL(target, cfg.ActuatorPath, cfg.HealthEndpoint)
	result := nodeResult{Address: safeURL(target), Endpoint: safeURL(endpoint), AvailabilityStatus: availabilityUnavailable, ProbeStatus: probeUnreachable, HealthStatus: "UNKNOWN"}
	if err != nil {
		result.Error = err.Error()
		return result
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(cfg.Timeout)*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	for key, value := range cfg.Headers {
		request.Header.Set(key, value)
	}
	if cfg.Username != "" {
		request.SetBasicAuth(cfg.Username, cfg.Password)
	}
	if cfg.BearerToken != "" {
		request.Header.Set("Authorization", "Bearer "+cfg.BearerToken)
	}
	started := time.Now()
	response, err := m.client(cfg).Do(request)
	result.DurationMS = time.Since(started).Milliseconds()
	if err != nil {
		result.Error = safeError(err)
		m.logger().WarnContext(parent, "actuator probe failed", "target", result.Address, "duration_ms", result.DurationMS, "error", result.Error)
		return result
	}
	defer response.Body.Close()
	result.HTTPStatus = response.StatusCode
	result.Reachable = true
	result.AvailabilityStatus = availabilityAvailable
	body, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if readErr != nil {
		result.ProbeStatus = probeInvalidResponse
		result.Error = readErr.Error()
		return result
	}
	if len(body) > maxResponseBytes {
		result.ProbeStatus = probeInvalidResponse
		if cfg.IncludeRawResponse {
			result.RawResponse = string(body[:maxResponseBytes])
			result.ResponseTruncated = true
		}
		result.Error = fmt.Sprintf("response exceeds %d bytes", maxResponseBytes)
		return result
	}
	if cfg.IncludeRawResponse {
		result.RawResponse = string(body)
	}
	var payload any
	jsonErr := json.Unmarshal(body, &payload)
	statusFound := false
	if jsonErr == nil {
		result.ResponseJSON = payload
		if object, ok := payload.(map[string]any); ok {
			if status, ok := object["status"].(string); ok && strings.TrimSpace(status) != "" {
				result.HealthStatus = strings.ToUpper(strings.TrimSpace(status))
				statusFound = true
			}
			if cfg.IncludeDetails {
				result.Details = object["details"]
			}
		}
	}
	if jsonErr != nil || !statusFound {
		result.ProbeStatus = probeInvalidResponse
		if jsonErr != nil {
			result.Error = "response body is not valid JSON: " + jsonErr.Error()
		} else if len(body) == 0 {
			result.Error = "response body is empty"
		} else {
			result.Error = "response JSON does not contain a string status"
		}
		return result
	}
	result.Success = response.StatusCode >= 200 && response.StatusCode < 300 && result.HealthStatus == cfg.ExpectedStatus
	if result.Success {
		result.ProbeStatus = probeHealthy
	} else {
		result.ProbeStatus = probeUnhealthy
		result.Error = fmt.Sprintf("HTTP %d, status %s", response.StatusCode, result.HealthStatus)
	}
	m.logger().InfoContext(parent, "actuator probe completed", "target", result.Address, "http_status", result.HTTPStatus, "health_status", result.HealthStatus, "success", result.Success, "duration_ms", result.DurationMS)
	return result
}

func (m *Module) client(cfg config) *http.Client {
	if m.HTTPClient != nil {
		return m.HTTPClient
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: !cfg.VerifyTLS} //nolint:gosec -- explicitly configured by the user.
	return &http.Client{Transport: transport}
}

func (m *Module) logger() *slog.Logger {
	if m.Logger != nil {
		return m.Logger
	}
	return slog.Default()
}

func endpointURL(target, actuatorPath, endpoint string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(target))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return "", errors.New("service address must be a valid http:// or https:// URL without credentials")
	}
	base := strings.TrimRight(parsed.Path, "/")
	actuator := "/" + strings.Trim(strings.TrimSpace(actuatorPath), "/")
	if base == "" || !(base == actuator || (strings.HasSuffix(base, actuator) && strings.HasSuffix(base[:len(base)-len(actuator)], "/"))) {
		base += actuator
	}
	parsed.Path = strings.TrimRight(base, "/") + "/" + strings.Trim(endpoint, "/")
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func configValue(raw json.RawMessage, key string) (any, bool) {
	var values map[string]any
	if json.Unmarshal(raw, &values) != nil {
		return nil, false
	}
	value, ok := values[key]
	return value, ok
}

func validateTarget(value string) error {
	_, err := endpointURL(value, "/actuator", "health")
	if err != nil {
		return fmt.Errorf("invalid service address %q: %w", value, err)
	}
	return nil
}

func safeURL(value string) string {
	parsed, err := url.Parse(value)
	if err != nil {
		return value
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String()
}

func safeError(err error) string {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Op + " request failed: " + urlErr.Err.Error()
	}
	return err.Error()
}

func aggregate(policy string, healthy, total, quorum int) bool {
	if total == 0 {
		return false
	}
	switch policy {
	case "any":
		return healthy > 0
	case "quorum":
		return healthy*100 >= total*quorum
	default:
		return healthy == total
	}
}

func summary(cfg config, healthy, total int, percent float64) string {
	return fmt.Sprintf("Spring Boot Actuator %s：%d/%d 节点健康（%.1f%%，期望 %s）", cfg.HealthEndpoint, healthy, total, percent, cfg.ExpectedStatus)
}

func singleSummary(cfg config, node nodeResult) string {
	if node.ProbeStatus == probeUnreachable {
		return fmt.Sprintf("Spring Boot Actuator %s：服务不可达（%d ms）", cfg.HealthEndpoint, node.DurationMS)
	}
	if node.ProbeStatus == probeInvalidResponse {
		return fmt.Sprintf("Spring Boot Actuator %s：响应无效（HTTP %d，%d ms）", cfg.HealthEndpoint, node.HTTPStatus, node.DurationMS)
	}
	status := node.HealthStatus
	if status == "" {
		status = "UNKNOWN"
	}
	return fmt.Sprintf("Spring Boot Actuator %s：%s（HTTP %d，%d ms）", cfg.HealthEndpoint, status, node.HTTPStatus, node.DurationMS)
}

func nodeError(node nodeResult) string {
	if node.Error != "" {
		return node.Error
	}
	return fmt.Sprintf("status %s", node.HealthStatus)
}

func nodeAsMap(node nodeResult) map[string]any {
	return map[string]any{
		"success": node.Success, "reachable": node.Reachable, "availability_status": node.AvailabilityStatus, "probe_status": node.ProbeStatus,
		"http_status": node.HTTPStatus, "health_status": node.HealthStatus, "duration_ms": node.DurationMS, "endpoint": node.Endpoint,
		"details": node.Details, "raw_response": node.RawResponse, "response_json": node.ResponseJSON,
		"response_truncated": node.ResponseTruncated, "error": node.Error,
	}
}

func nodeErrorCode(node nodeResult) string {
	switch node.ProbeStatus {
	case probeUnreachable:
		return "actuator_unreachable"
	case probeInvalidResponse:
		return "actuator_invalid_response"
	default:
		return "actuator_unhealthy"
	}
}

func clusterProbeStatus(healthy, reachable, total int) string {
	if reachable == 0 {
		return "unavailable"
	}
	if healthy == total {
		return "healthy"
	}
	if healthy == 0 {
		return "unhealthy"
	}
	return "degraded"
}

func nodesAsAny(nodes []nodeResult) []any {
	result := make([]any, len(nodes))
	for index, node := range nodes {
		value := nodeAsMap(node)
		value["address"] = node.Address
		result[index] = value
	}
	return result
}

func failedObservation(code string, err error) sdk.Observation {
	return sdk.Observation{Success: false, SchemaVersion: resultSchemaVersion, Result: map[string]any{"success": false}, ErrorCode: code, ErrorMessage: err.Error()}
}

func clone(source map[string]any) map[string]any {
	result := make(map[string]any, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func stringValue(values map[string]any, key string) string {
	if value, ok := values[key].(string); ok {
		return strings.TrimSpace(value)
	}
	return ""
}

func intValue(values map[string]any, key string, fallback int) int {
	switch value := values[key].(type) {
	case float64:
		return int(value)
	case int:
		return value
	}
	return fallback
}

func boolValue(values map[string]any, key string, fallback bool) bool {
	if value, ok := values[key].(bool); ok {
		return value
	}
	return fallback
}

func stringSlice(value any) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	if text, ok := value.(string); ok {
		lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
		result := make([]string, 0, len(lines))
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line != "" {
				result = append(result, line)
			}
		}
		return result, nil
	}
	items, ok := value.([]any)
	if !ok {
		if typed, typedOK := value.([]string); typedOK {
			return typed, nil
		}
		return nil, errors.New("must be an array of URLs")
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		value, ok := item.(string)
		if !ok || strings.TrimSpace(value) == "" {
			return nil, errors.New("must contain only non-empty strings")
		}
		result = append(result, strings.TrimSpace(value))
	}
	return result, nil
}

func stringMap(value any) (map[string]string, error) {
	result := map[string]string{}
	if value == nil {
		return result, nil
	}
	items, ok := value.(map[string]any)
	if !ok {
		if typed, typedOK := value.(map[string]string); typedOK {
			return typed, nil
		}
		return nil, errors.New("must be an object of string values")
	}
	for key, item := range items {
		value, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("header %q must be a string", key)
		}
		result[key] = value
	}
	return result, nil
}

func validateHeaders(headers map[string]string) error {
	for key, value := range headers {
		if strings.TrimSpace(key) == "" || strings.ContainsAny(key, "\r\n") || strings.ContainsAny(value, "\r\n") {
			return errors.New("headers must contain valid names and values")
		}
	}
	return nil
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
