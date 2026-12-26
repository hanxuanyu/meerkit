package douyin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hanxuanyu/meerkit/plugins/social-media/internal/profile"
	"github.com/hanxuanyu/meerkit/sdk"
)

type snapshot = profile.Snapshot
type metricNode = profile.MetricNode

const testConfig = `{"sec_user_id":"MS4w_test-id","agent_id":"agent"}`

func validSnapshot() snapshot {
	return snapshot{URL: profileURL("MS4w_test-id"), AuthState: "logged_in", ProfileMatches: 1, Nickname: "博主🏃🏻‍♀️", Handle: "test", Metrics: map[string]metricNode{
		"followers": {Matches: 1, Visible: true, Label: "粉丝", Raw: "1.2万"}, "works": {Matches: 1, Visible: true, Label: "作品", Raw: "106"},
		"total_likes": {Matches: 1, Visible: true, Label: "获赞", Raw: "6.8万"}, "following": {Matches: 1, Visible: true, Label: "关注", Raw: "0"},
	}}
}

type fakeBrowser struct {
	targets  sdk.BrowserTargets
	listErr  error
	requests []sdk.BrowserActionRequest
	samples  []snapshot
	reads    int
	hook     func(context.Context, sdk.BrowserActionRequest) (sdk.BrowserActionResult, bool)
}

func newFake() *fakeBrowser {
	return &fakeBrowser{targets: sdk.BrowserTargets{AgentID: "agent", Windows: []sdk.BrowserWindow{{ID: 1, Type: "normal", Focused: true, Tabs: []sdk.BrowserTab{{ID: 10}}}}}, samples: []snapshot{validSnapshot()}}
}
func (b *fakeBrowser) ListTargets(_ context.Context, agent string) (sdk.BrowserTargets, error) {
	if agent != "agent" {
		return sdk.BrowserTargets{}, fmt.Errorf("unexpected agent %q", agent)
	}
	return b.targets, b.listErr
}
func (b *fakeBrowser) StartNetworkCapture(context.Context, sdk.BrowserNetworkStartRequest) (sdk.BrowserCapture, error) {
	panic("DOM monitor must never capture network traffic")
}
func (b *fakeBrowser) ExecuteAction(ctx context.Context, req sdk.BrowserActionRequest) (sdk.BrowserActionResult, error) {
	b.requests = append(b.requests, req)
	if b.hook != nil {
		if result, handled := b.hook(ctx, req); handled {
			return result, nil
		}
	}
	result := sdk.BrowserActionResult{Success: true, Target: sdk.BrowserTarget{AgentID: "agent", WindowID: 1, TabID: 11}}
	if req.Action.Type == "runtime.evaluate" {
		data := b.samples[min(b.reads, len(b.samples)-1)]
		b.reads++
		result.Data = map[string]any{"value": data}
	}
	return result, nil
}

func TestConfig(t *testing.T) {
	for _, raw := range []string{testConfig, `{"sec_user_id":"id"}`, `{"sec_user_id":"id","timeout_seconds":5}`, `{"sec_user_id":"id","timeout_seconds":180}`} {
		if _, err := decodeConfig(json.RawMessage(raw)); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	for _, raw := range []string{"", "null", "[]", "{}", `{"sec_user_id":"id","agent_id":null}`, `{"sec_user_id":"id","timeout_seconds":null}`, `{"sec_user_id":null}`, `{"sec_user_id":"self"}`, `{"sec_user_id":"https://www.douyin.com/user/id"}`, `{"sec_user_id":"../id"}`, `{"sec_user_id":"id?x=1"}`, `{"sec_user_id":"id","other":1}`, `{"sec_user_id":"id","timeout_seconds":0}`, `{"sec_user_id":"id","timeout_seconds":181}`, `{"sec_user_id":"id","agent_id":" a "}`, testConfig + "{}", `{"sec_user_id":"` + strings.Repeat("a", 513) + `"}`} {
		if _, err := decodeConfig(json.RawMessage(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	config, _ := decodeConfig(json.RawMessage(`{"sec_user_id":"id"}`))
	if config.TimeoutSeconds != 60 || !config.VerifyLogin {
		t.Fatal(config)
	}
	config, err := decodeConfig(json.RawMessage(`{"sec_user_id":"id","verify_login":false}`))
	if err != nil || config.VerifyLogin {
		t.Fatalf("disabled login verification: %+v %v", config, err)
	}
	for _, value := range []string{`null`, `"false"`, `0`} {
		if _, err := decodeConfig(json.RawMessage(`{"sec_user_id":"id","verify_login":` + value + `}`)); err == nil {
			t.Errorf("accepted verify_login=%s", value)
		}
	}
	if _, err := sdk.NewProvider(New(nil)).ListModules(); err != nil {
		t.Fatal(err)
	}
}

func TestInspect(t *testing.T) {
	config, _ := decodeConfig(json.RawMessage(testConfig))
	result, err := New(nil).collector(config).Inspect(validSnapshot())
	if err != nil || result["followers_count"] != int64(12000) || result["followers_approximate"] != true || result["following_count"] != int64(0) || result["following_approximate"] != false {
		t.Fatalf("%v %v", result, err)
	}
	for _, tc := range []struct {
		name, code string
		mutate     func(*snapshot)
	}{
		{"logged out with public counts", "login_required", func(s *snapshot) { s.AuthState = "logged_out" }},
		{"unknown login", "pending", func(s *snapshot) { s.AuthState = "unknown" }},
		{"captcha", "page_blocked", func(s *snapshot) { s.Blocked = true }},
		{"wrong account", "identity_mismatch", func(s *snapshot) { s.URL = profileURL("other") }},
		{"wrong domain", "identity_mismatch", func(s *snapshot) { s.URL = "https://www.douyin.com.evil/user/MS4w_test-id" }},
		{"blank page", "pending", func(s *snapshot) { s.URL = "about:blank" }},
		{"no profile", "pending", func(s *snapshot) { s.ProfileMatches = 0 }},
		{"duplicate profile", "pending", func(s *snapshot) { s.ProfileMatches = 2 }},
		{"empty nickname", "pending", func(s *snapshot) { s.Nickname = " " }},
		{"missing metric", "pending", func(s *snapshot) { delete(s.Metrics, "followers") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := validSnapshot()
			tc.mutate(&s)
			_, err := New(nil).collector(config).Inspect(s)
			if err == nil {
				t.Fatal("unexpected success")
			}
			var pending *profile.PendingError
			var typed *profile.ExecutionError
			if tc.code == "pending" {
				if !errors.As(err, &pending) {
					t.Fatal(err)
				}
			} else if !errors.As(err, &typed) || typed.Code != tc.code {
				t.Fatal(err)
			}
		})
	}
	for _, key := range []string{"followers", "works", "total_likes", "following"} {
		for _, raw := range []string{"", "--", "1.2", "9007199254740992"} {
			s := validSnapshot()
			node := s.Metrics[key]
			node.Raw = raw
			s.Metrics[key] = node
			if _, err := New(nil).collector(config).Inspect(s); err == nil {
				t.Fatalf("accepted %s %q", key, raw)
			}
		}
		for _, mutate := range []func(*metricNode){func(n *metricNode) { n.Matches = 2 }, func(n *metricNode) { n.Visible = false }, func(n *metricNode) { n.Truncated = true }, func(n *metricNode) { n.Label = "invalid" }} {
			s := validSnapshot()
			n := s.Metrics[key]
			mutate(&n)
			s.Metrics[key] = n
			if _, err := New(nil).collector(config).Inspect(s); err == nil {
				t.Fatal("accepted malformed node")
			}
		}
		for _, raw := range []string{"0", "1.2万", "1.2亿", "1.2W"} {
			s := validSnapshot()
			n := s.Metrics[key]
			n.Raw = raw
			s.Metrics[key] = n
			if _, err := New(nil).collector(config).Inspect(s); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestExecuteLifecycle(t *testing.T) {
	b := newFake()
	pending := validSnapshot()
	n := pending.Metrics["followers"]
	n.Raw = ""
	pending.Metrics["followers"] = n
	b.samples = []snapshot{pending, validSnapshot(), validSnapshot()}
	m := New(b)
	m.pollInterval = time.Millisecond
	observation, err := m.Execute(context.Background(), json.RawMessage(testConfig))
	if err != nil || !observation.Success || b.reads != 3 {
		t.Fatalf("%+v %v reads=%d", observation, err, b.reads)
	}
	if observation.Result["nickname"] != "博主🏃🏻‍♀️" || observation.Result["observed_at"] == nil || observation.ResultSets["profile"]["followers_raw"] != "1.2万" {
		t.Fatal(observation)
	}
	var actions []string
	for _, req := range b.requests {
		actions = append(actions, req.Action.Type)
		if req.Target.AgentID != "agent" || req.TimeoutMS < 1000 {
			t.Fatal(req)
		}
		if req.Action.Type != "tab.open" && req.Target.TabID != 11 {
			t.Fatal("touched existing tab", req)
		}
	}
	if strings.Join(actions, ",") != "tab.open,tab.navigate,runtime.evaluate,runtime.evaluate,runtime.evaluate,tab.close" {
		t.Fatal(actions)
	}
	if b.requests[0].Action.Params["url"] != "about:blank" || b.requests[0].Action.Params["active"] != false || b.requests[1].Action.Params["url"] != profileURL("MS4w_test-id") {
		t.Fatal(b.requests)
	}
}

func TestExecuteWithoutLoginVerification(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		mutate     func(*snapshot)
	}{
		{"logged out", "", func(s *snapshot) { s.AuthState = "logged_out" }},
		{"unknown login", "", func(s *snapshot) { s.AuthState = "unknown" }},
		{"unchecked login", "", func(s *snapshot) { s.AuthState = "unchecked" }},
		{"captcha", "page_blocked", func(s *snapshot) { s.AuthState = "logged_out"; s.Blocked = true }},
		{"wrong account", "identity_mismatch", func(s *snapshot) { s.AuthState = "logged_out"; s.URL = profileURL("other") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			browser := newFake()
			tc.mutate(&browser.samples[0])
			observation, err := New(browser).Execute(context.Background(), json.RawMessage(`{"sec_user_id":"MS4w_test-id","agent_id":"agent","verify_login":false}`))
			if err != nil || observation.ErrorCode != tc.code || observation.Success != (tc.code == "") {
				t.Fatalf("observation=%+v err=%v", observation, err)
			}
			if observation.Success && (browser.reads != 2 || observation.Result["followers_count"] != int64(12000)) {
				t.Fatalf("invalid public observation: %+v reads=%d", observation, browser.reads)
			}
			for _, req := range browser.requests {
				if req.Action.Type == "runtime.evaluate" && !strings.HasSuffix(req.Action.Params["expression"].(string), ")(false)") {
					t.Fatal("login verification was not disabled in the DOM snapshot")
				}
			}
			if browser.requests[len(browser.requests)-1].Action.Type != "tab.close" {
				t.Fatal("owned tab was not closed")
			}
		})
	}
}

func TestPublicCollectionStillRequiresCompleteData(t *testing.T) {
	browser := newFake()
	browser.samples[0].AuthState = "logged_out"
	delete(browser.samples[0].Metrics, "followers")
	m := New(browser)
	m.pollInterval = time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	_, err := m.collector(Config{SecUserID: "MS4w_test-id", Options: profile.Options{VerifyLogin: false}}).Poll(ctx, sdk.BrowserTarget{})
	var typed *profile.ExecutionError
	if !errors.As(err, &typed) || typed.Code != "data_not_ready" {
		t.Fatalf("expected incomplete public counts to fail with data_not_ready: %v", err)
	}
}

func TestExecuteFailures(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		setup      func(*fakeBrowser)
	}{
		{"disconnected", "browser_unavailable", func(b *fakeBrowser) { b.listErr = errors.New("offline") }},
		{"wrong agent", "browser_unavailable", func(b *fakeBrowser) { b.targets.AgentID = "other" }},
		{"logged out", "login_required", func(b *fakeBrowser) { b.samples[0].AuthState = "logged_out" }},
		{"login lost after ready", "login_required", func(b *fakeBrowser) {
			s := validSnapshot()
			s.AuthState = "logged_out"
			b.samples = append(b.samples, s)
		}},
		{"navigation failed", "browser_action_failed", func(b *fakeBrowser) {
			b.hook = func(_ context.Context, r sdk.BrowserActionRequest) (sdk.BrowserActionResult, bool) {
				return sdk.BrowserActionResult{Success: false, Error: "failed"}, r.Action.Type == "tab.navigate"
			}
		}},
		{"invalid snapshot", "invalid_browser_response", func(b *fakeBrowser) {
			b.hook = func(_ context.Context, r sdk.BrowserActionRequest) (sdk.BrowserActionResult, bool) {
				return sdk.BrowserActionResult{Success: true, Data: map[string]any{"value": "bad"}}, r.Action.Type == "runtime.evaluate"
			}
		}},
		{"existing tab returned", "invalid_browser_response", func(b *fakeBrowser) {
			b.hook = func(_ context.Context, r sdk.BrowserActionRequest) (sdk.BrowserActionResult, bool) {
				return sdk.BrowserActionResult{Success: true, Target: sdk.BrowserTarget{AgentID: "agent", TabID: 10}}, r.Action.Type == "tab.open"
			}
		}},
		{"missing target", "invalid_browser_response", func(b *fakeBrowser) {
			b.hook = func(_ context.Context, r sdk.BrowserActionRequest) (sdk.BrowserActionResult, bool) {
				return sdk.BrowserActionResult{Success: true}, r.Action.Type == "tab.open"
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newFake()
			tc.setup(b)
			obs, err := New(b).Execute(context.Background(), json.RawMessage(testConfig))
			if err != nil || obs.Success || obs.ErrorCode != tc.code || obs.ErrorMessage == "" || len(obs.Result) != 0 || len(obs.ResultSets["profile"]) != 0 {
				t.Fatalf("%+v %v", obs, err)
			}
			for _, r := range b.requests {
				if r.Action.Type == "tab.close" && r.Target.TabID != 11 {
					t.Fatal("closed existing tab")
				}
			}
		})
	}
}

func TestCancellationCleansOwnedTab(t *testing.T) {
	b := newFake()
	ctx, cancel := context.WithCancel(context.Background())
	closed := false
	b.hook = func(cleanup context.Context, r sdk.BrowserActionRequest) (sdk.BrowserActionResult, bool) {
		if r.Action.Type == "tab.navigate" {
			cancel()
		}
		if r.Action.Type == "tab.close" {
			closed = true
			if cleanup.Err() != nil {
				t.Fatal("cleanup context already canceled")
			}
		}
		return sdk.BrowserActionResult{}, false
	}
	obs, err := New(b).Execute(ctx, json.RawMessage(testConfig))
	if err != nil || obs.ErrorCode != "canceled" || !closed {
		t.Fatalf("%+v %v closed=%v", obs, err, closed)
	}
}

func TestPollTimeout(t *testing.T) {
	for _, auth := range []string{"unknown", "logged_in"} {
		b := newFake()
		b.samples[0].AuthState = auth
		b.samples[0].ProfileMatches = 0
		m := New(b)
		m.pollInterval = time.Millisecond
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		_, err := m.collector(Config{SecUserID: "MS4w_test-id", Options: profile.Options{VerifyLogin: true}}).Poll(ctx, sdk.BrowserTarget{})
		cancel()
		var typed *profile.ExecutionError
		want := "data_not_ready"
		if auth == "unknown" {
			want = "login_state_unknown"
		}
		if !errors.As(err, &typed) || typed.Code != want {
			t.Fatalf("%s: %v", auth, err)
		}
	}
}

func TestPopupInvalidTargets(t *testing.T) {
	for _, tc := range []struct {
		name    string
		target  sdk.BrowserTarget
		cleanup bool
	}{
		{"existing window", sdk.BrowserTarget{AgentID: "agent", WindowID: 1, TabID: 11}, false},
		{"existing tab", sdk.BrowserTarget{AgentID: "agent", WindowID: 2, TabID: 10}, false},
		{"different agent", sdk.BrowserTarget{AgentID: "other", WindowID: 2, TabID: 11}, false},
		{"new window without tab", sdk.BrowserTarget{AgentID: "agent", WindowID: 2}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newFake()
			b.hook = func(_ context.Context, req sdk.BrowserActionRequest) (sdk.BrowserActionResult, bool) {
				return sdk.BrowserActionResult{Success: true, Target: tc.target}, req.Action.Type == "window.open"
			}
			obs, err := New(b).Execute(context.Background(), json.RawMessage(`{"sec_user_id":"id","agent_id":"agent","capture_mode":"popup"}`))
			if err != nil || obs.ErrorCode != "invalid_browser_response" {
				t.Fatalf("%+v %v", obs, err)
			}
			if tc.cleanup {
				if len(b.requests) != 2 || b.requests[1].Action.Type != "window.close" || b.requests[1].Target != tc.target {
					t.Fatalf("expected cleanup of newly created window: %+v", b.requests)
				}
			} else if len(b.requests) != 1 {
				t.Fatalf("unexpected action on unowned target: %+v", b.requests)
			}
		})
	}
}

func TestPopupLifecycle(t *testing.T) {
	for _, loggedOut := range []bool{false, true} {
		b := newFake()
		if loggedOut {
			b.samples[0].AuthState = "logged_out"
		}
		b.hook = func(ctx context.Context, req sdk.BrowserActionRequest) (sdk.BrowserActionResult, bool) {
			if req.Action.Type == "window.open" {
				if req.Target.WindowID != 0 || req.Action.Params["type"] != "popup" || req.Action.Params["width"] != 1180 {
					t.Fatal(req)
				}
				return sdk.BrowserActionResult{Success: true, Target: sdk.BrowserTarget{AgentID: "agent", WindowID: 2, TabID: 11}}, true
			}
			if req.Target.WindowID != 2 {
				t.Fatal("wrong window", req)
			}
			if req.Action.Type == "window.close" && (req.Target.TabID != 0 || ctx.Err() != nil) {
				t.Fatal("invalid cleanup", req)
			}
			return sdk.BrowserActionResult{}, false
		}
		obs, err := New(b).Execute(context.Background(), json.RawMessage(`{"sec_user_id":"MS4w_test-id","agent_id":"agent","capture_mode":"popup"}`))
		if err != nil || obs.Success == loggedOut {
			t.Fatalf("%+v %v", obs, err)
		}
		if b.requests[len(b.requests)-1].Action.Type != "window.close" {
			t.Fatal("window not closed")
		}
	}
	if err := New(nil).ValidateConfig(json.RawMessage(`{"sec_user_id":"id","capture_mode":"hidden"}`)); err == nil {
		t.Fatal("invalid capture mode accepted")
	}
}
