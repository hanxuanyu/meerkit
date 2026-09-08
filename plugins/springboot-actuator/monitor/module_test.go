package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/hanxuanyu/meerkit/sdk"
)

func TestDescriptorMatchesManifestShape(t *testing.T) {
	single := NewSingle().Descriptor()
	cluster := NewCluster().Descriptor()
	if single.Type != "springboot-actuator-single" || cluster.Type != "springboot-actuator-cluster" {
		t.Fatalf("unexpected descriptor identities: %#v %#v", single, cluster)
	}
	if !single.Parameters[0].Required || !cluster.Parameters[0].Required {
		t.Fatal("target parameters must be required")
	}
	if _, ok := single.ConfigSchema["properties"].(map[string]any)["service_cluster"]; ok {
		t.Fatal("single-node schema must not expose service_cluster")
	}
	if _, ok := cluster.ConfigSchema["properties"].(map[string]any)["service_address"]; ok {
		t.Fatal("cluster schema must not expose service_address")
	}
	if single.ResultSets[0].Key != "health" || cluster.ResultSets[0].Key != "cluster" {
		t.Fatalf("unexpected result set keys: %q %q", single.ResultSets[0].Key, cluster.ResultSets[0].Key)
	}
	if _, err := sdk.NewProvider(NewSingle(), NewCluster()).ListModules(); err != nil {
		t.Fatalf("descriptor rejected: %v", err)
	}
}

func TestValidateConfigRequiresModeSpecificTarget(t *testing.T) {
	for name, raw := range map[string]string{
		"missing single": `{}`,
		"bad single":     `{"service_address":"ftp://one.test"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := NewSingle().ValidateConfig(json.RawMessage(raw)); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
	if err := NewCluster().ValidateConfig(json.RawMessage(`{}`)); err == nil {
		t.Fatal("expected cluster required error")
	}
	if err := NewCluster().ValidateConfig(json.RawMessage(`{"service_cluster":"http://one.test\nhttp://two.test"}`)); err != nil {
		t.Fatalf("newline-delimited service cluster rejected: %v", err)
	}
}

func TestExecuteProbesClusterAndAggregatesAnyPolicy(t *testing.T) {
	module := &Module{Mode: clusterMode, HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/app/actuator/health/readiness" {
			return response(http.StatusNotFound, `{"status":"UNKNOWN"}`), nil
		}
		if strings.Contains(request.URL.Host, "healthy") {
			return response(http.StatusOK, `{"status":"UP","details":{"db":{"status":"UP"}}}`), nil
		}
		return response(http.StatusServiceUnavailable, `{"status":"DOWN"}`), nil
	})}}
	config, _ := json.Marshal(map[string]any{"service_cluster": []string{"http://healthy.test/app", "http://down.test/app"}, "health_endpoint": "health/readiness", "cluster_policy": "any"})
	observation, err := module.Execute(context.Background(), config)
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if !observation.Success || observation.Result["healthy_nodes"] != 1 {
		t.Fatalf("unexpected aggregate result: %#v", observation.Result)
	}
	if !strings.Contains(observation.Summary, "1/2") {
		t.Fatalf("unexpected summary: %s", observation.Summary)
	}
	if observation.Result["cluster_status"] != "degraded" || observation.Result["reachable_nodes"] != 2 || observation.Result["unreachable_nodes"] != 0 || observation.Result["unhealthy_nodes"] != 1 {
		t.Fatalf("unexpected cluster availability fields: %#v", observation.Result)
	}
}

func TestExecuteReturnsUnhealthyObservationForDownNode(t *testing.T) {
	module := &Module{Mode: singleMode, HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusServiceUnavailable, `{"status":"DOWN"}`), nil
	})}}
	config, _ := json.Marshal(map[string]any{"service_address": "http://down.test"})
	observation, err := module.Execute(context.Background(), config)
	if err != nil || observation.Success || observation.ErrorCode != "actuator_unhealthy" {
		t.Fatalf("unexpected unhealthy result: observation=%#v error=%v", observation, err)
	}
	if observation.Result["health_status"] != "DOWN" || observation.Result["reachable"] != true || observation.Result["probe_status"] != "unhealthy" {
		t.Fatalf("unexpected single-node result: %#v", observation.Result)
	}
	if observation.Result["raw_response"] != `{"status":"DOWN"}` {
		t.Fatalf("raw response missing: %#v", observation.Result)
	}
}

func TestExecuteTreatsUnreachableAsUnavailable(t *testing.T) {
	module := &Module{Mode: singleMode, HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, &url.Error{Op: "Get", URL: "http://down.test/actuator/health", Err: errors.New("connection refused")}
	})}}
	config := json.RawMessage(`{"service_address":"http://down.test"}`)
	observation, err := module.Execute(context.Background(), config)
	if err != nil || observation.Success || observation.ErrorCode != "actuator_unreachable" {
		t.Fatalf("unexpected unreachable result: observation=%#v error=%v", observation, err)
	}
	if observation.Result["reachable"] != false || observation.Result["availability_status"] != "unavailable" || observation.Result["probe_status"] != "unreachable" {
		t.Fatalf("unexpected availability fields: %#v", observation.Result)
	}
	for _, key := range []string{"success", "reachable", "availability_status", "probe_status", "http_status", "health_status", "duration_ms", "endpoint", "details", "raw_response", "response_json", "response_truncated", "error"} {
		if _, ok := observation.ResultSets["health"][key]; !ok {
			t.Fatalf("unreachable result set misses field %q: %#v", key, observation.ResultSets["health"])
		}
	}
}

func TestExecuteKeepsRawResponseForInvalidActuatorPayload(t *testing.T) {
	module := &Module{Mode: singleMode, HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, `not-json`), nil
	})}}
	observation, err := module.Execute(context.Background(), json.RawMessage(`{"service_address":"http://one.test"}`))
	if err != nil || observation.ErrorCode != "actuator_invalid_response" {
		t.Fatalf("unexpected invalid payload result: observation=%#v error=%v", observation, err)
	}
	if observation.Result["probe_status"] != "invalid_response" || observation.Result["availability_status"] != "available" || observation.Result["raw_response"] != "not-json" {
		t.Fatalf("unexpected invalid payload fields: %#v", observation.Result)
	}
}

func TestExecuteAcceptsExplicitUnknownActuatorStatusWhenConfigured(t *testing.T) {
	module := &Module{Mode: singleMode, HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, `{"status":"UNKNOWN"}`), nil
	})}}
	config := json.RawMessage(`{"service_address":"http://one.test","expected_status":"UNKNOWN"}`)
	observation, err := module.Execute(context.Background(), config)
	if err != nil || !observation.Success || observation.Result["probe_status"] != "healthy" {
		t.Fatalf("explicit UNKNOWN should be a valid configured status: observation=%#v error=%v", observation, err)
	}
}

func TestExecuteCanOmitRawResponseWhileKeepingParsedJSON(t *testing.T) {
	module := &Module{Mode: singleMode, HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, `{"status":"UP","details":{"db":{"status":"UP"}}}`), nil
	})}}
	observation, err := module.Execute(context.Background(), json.RawMessage(`{"service_address":"http://one.test","include_raw_response":false}`))
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if observation.Result["raw_response"] != "" {
		t.Fatalf("raw response should be empty when disabled: %#v", observation.Result)
	}
	if _, ok := observation.Result["response_json"]; !ok {
		t.Fatalf("parsed JSON should remain available: %#v", observation.Result)
	}
}

func TestSingleExecuteReturnsOnlySingleNodeFields(t *testing.T) {
	module := &Module{Mode: singleMode, HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, `{"status":"UP","details":{"db":{"status":"UP"}}}`), nil
	})}}
	config, _ := json.Marshal(map[string]any{"service_address": "http://one.test"})
	observation, err := module.Execute(context.Background(), config)
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	for _, key := range []string{"policy", "healthy_nodes", "total_nodes", "healthy_percent", "nodes"} {
		if _, ok := observation.Result[key]; ok {
			t.Fatalf("single result contains cluster field %q: %#v", key, observation.Result)
		}
	}
	for _, key := range []string{"success", "reachable", "http_status", "health_status", "duration_ms", "endpoint", "details"} {
		if _, ok := observation.Result[key]; !ok {
			t.Fatalf("single result misses field %q: %#v", key, observation.Result)
		}
	}
	if _, ok := observation.ResultSets["health"]; !ok {
		t.Fatalf("single result set missing: %#v", observation.ResultSets)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return fn(request) }

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestEndpointURLPreservesApplicationContextPath(t *testing.T) {
	value, err := endpointURL("https://example.test/app?token=secret", "/actuator", "health")
	if err != nil {
		t.Fatal(err)
	}
	if value != "https://example.test/app/actuator/health" {
		t.Fatalf("endpoint = %q", value)
	}
}
