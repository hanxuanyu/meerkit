package xiaohongshu

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hanxuanyu/meerkit/plugins/social-media/internal/profile"
	"github.com/hanxuanyu/meerkit/sdk"
)

const id = "0123456789abcdef01234567"
const configJSON = `{"user_id":"` + id + `"}`

func TestConfig(t *testing.T) {
	config, err := decodeConfig(json.RawMessage(configJSON))
	if err != nil || !config.VerifyLogin || config.TimeoutSeconds != 60 || config.CaptureMode != "background_tab" || config.UserID != id {
		t.Fatalf("%+v %v", config, err)
	}
	for _, raw := range []string{`{}`, `{"user_id":"12345678"}`, `{"user_id":"https://www.xiaohongshu.com/user/profile/` + id + `"}`, `{"user_id":"` + id + `?a=b"}`, `{"user_id":"` + id + `","verify_login":null}`, `{"user_id":"` + id + `","timeout_seconds":4}`, `{"user_id":"` + id + `","capture_mode":"bad"}`, `{"user_id":"` + id + `","other":true}`} {
		if err := New(nil).ValidateConfig(json.RawMessage(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestCount(t *testing.T) {
	for _, tc := range []struct {
		raw    string
		value  int64
		approx bool
	}{
		{"0", 0, false}, {"1,234", 1234, false}, {"999+", 999, true},
		{"9999", 9999, false}, {"10000", 10000, false}, {"10,001", 10001, false},
		{"1万", 10000, true}, {"1万+", 10000, true}, {"2.5万+", 25000, true},
		{"1.2w", 12000, true}, {"351.2W", 3512000, true}, {"1.1亿", 110000000, true},
	} {
		got, err := parseCount(tc.raw, true)
		if err != nil || got.Raw != tc.raw || got.Value != tc.value || got.Approximate != tc.approx {
			t.Errorf("%s: %+v %v", tc.raw, got, err)
		}
	}
	for _, raw := range []string{"", "--", "+1", "1万++", "1 +", "1.1+", "9007199254740992+"} {
		if _, err := parseCount(raw, true); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}

func sample() profile.Snapshot {
	return profile.Snapshot{URL: "https://www.xiaohongshu.com/user/profile/" + id, ProfileMatches: 1, Nickname: "测试博主", Handle: "test", AuthState: "logged_out", Metrics: map[string]profile.MetricNode{
		"following":          {Matches: 1, Visible: true, Label: "关注", Raw: "9"},
		"followers":          {Matches: 1, Visible: true, Label: "粉丝", Raw: "1万+"},
		"likes_and_collects": {Matches: 1, Visible: true, Label: "获赞与收藏", Raw: "1万+"},
	}}
}

func TestPublicProfile(t *testing.T) {
	cfg, _ := decodeConfig(json.RawMessage(`{"user_id":"` + id + `","verify_login":false}`))
	collector := New(nil).collector(cfg)
	s := sample()
	got, err := collector.Inspect(s)
	if err != nil || got["followers_count"] != int64(10000) || got["likes_and_collects_approximate"] != true || got["following_count"] != int64(9) || got["total_likes_count"] != nil {
		t.Fatalf("%+v %v", got, err)
	}
	for _, key := range []string{"works_count", "works_raw", "works_approximate"} {
		if _, exists := got[key]; exists {
			t.Errorf("unexpected %s without an explicit total", key)
		}
	}
	s.Metrics["works"] = profile.MetricNode{Matches: 1, Visible: true, Label: "笔记", Raw: "36"}
	got, err = collector.Inspect(s)
	if err != nil || got["works_count"] != int64(36) || got["works_approximate"] != true || got["following_approximate"] != true {
		t.Fatalf("%+v %v", got, err)
	}
	for raw, want := range map[string]any{"--": nil, "0": int64(0), "2万+": int64(20000)} {
		s.Metrics["works"] = profile.MetricNode{Matches: 1, Visible: true, Label: "笔记", Raw: raw}
		got, err = collector.Inspect(s)
		if err != nil || got["followers_raw"] != "1万+" {
			t.Fatalf("optional count %q invalidated the profile: %v", raw, err)
		}
		if got["works_count"] != want {
			t.Errorf("unexpected note total for %q: %v", raw, got)
		}
	}
	for _, tc := range []struct {
		code   string
		mutate func(*profile.Snapshot)
	}{
		{"page_blocked", func(s *profile.Snapshot) { s.Blocked = true }},
		{"identity_mismatch", func(s *profile.Snapshot) { s.URL += "a" }},
		{"identity_mismatch", func(s *profile.Snapshot) { s.URL = "https://www.xiaohongshu.com.example/user/profile/" + id }},
		{"pending", func(s *profile.Snapshot) { s.ProfileMatches = 2 }},
		{"pending", func(s *profile.Snapshot) { delete(s.Metrics, "followers") }},
		{"pending", func(s *profile.Snapshot) {
			n := s.Metrics["likes_and_collects"]
			n.Label = "获赞"
			s.Metrics["likes_and_collects"] = n
		}},
		{"pending", func(s *profile.Snapshot) { n := s.Metrics["following"]; n.Visible = false; s.Metrics["following"] = n }},
	} {
		bad := sample()
		tc.mutate(&bad)
		_, err := collector.Inspect(bad)
		var pending *profile.PendingError
		var failure *profile.ExecutionError
		if tc.code == "pending" && errors.As(err, &pending) {
			continue
		}
		if !errors.As(err, &failure) || failure.Code != tc.code {
			t.Errorf("want %s, got %v", tc.code, err)
		}
	}
	collector.VerifyLogin = true
	if _, err := collector.Inspect(sample()); err == nil {
		t.Fatal("accepted logged out profile")
	}
}

type browser struct {
	sdk.BrowserClient
	reads      int
	closed     bool
	loggedOut  bool
	onSnapshot func(*profile.Snapshot, string)
}

func (b *browser) ListTargets(context.Context, string) (sdk.BrowserTargets, error) {
	return sdk.BrowserTargets{AgentID: "agent", Windows: []sdk.BrowserWindow{{ID: 1, Type: "normal", Tabs: []sdk.BrowserTab{{ID: 5}}}}}, nil
}

func (b *browser) ExecuteAction(_ context.Context, req sdk.BrowserActionRequest) (sdk.BrowserActionResult, error) {
	res := sdk.BrowserActionResult{Success: true, Target: sdk.BrowserTarget{AgentID: "agent", WindowID: 1, TabID: 6}}
	switch req.Action.Type {
	case "tab.open":
		if req.Action.Params["active"] != false {
			return res, errors.New("unexpected foreground tab")
		}
	case "tab.navigate":
		if req.Action.Params["url"] != sample().URL {
			return res, errors.New("wrong profile URL")
		}
	case "runtime.evaluate":
		s := sample()
		if !b.loggedOut {
			s.AuthState = "logged_in"
		}
		if b.reads == 0 {
			s.Metrics["works"] = profile.MetricNode{Matches: 1, Visible: true, Label: "笔记", Raw: "36"}
		}
		b.reads++
		if b.onSnapshot != nil {
			b.onSnapshot(&s, req.Action.Params["expression"].(string))
		}
		res.Data = map[string]any{"value": s}
	case "tab.close":
		b.closed = req.Target.TabID == 6
	default:
		return res, errors.New("unexpected browser operation")
	}
	return res, nil
}

func TestLargeProfileDetails(t *testing.T) {
	b := &browser{}
	opens := 0
	b.onSnapshot = func(s *profile.Snapshot, expr string) {
		if strings.HasSuffix(expr, `)(true,"`+s.URL+`")`) {
			opens++
			s.DetailsOpened = true
		}
		for key, raw := range map[string]string{"followers": "1.2万", "following": "52", "likes_and_collects": "351.2万"} {
			node := s.Metrics[key]
			node.Raw = raw
			s.Metrics[key] = node
		}
		if b.reads >= 4 {
			s.DetailsReady = true
			s.Metrics["works"] = profile.MetricNode{Matches: 1, Visible: true, Label: "当前发布笔记数", Raw: "1.3万"}
			s.Metrics["total_likes"] = profile.MetricNode{Matches: 1, Visible: true, Label: "当前获得点赞数", Raw: "320.6万"}
			s.Metrics["total_collects"] = profile.MetricNode{Matches: 1, Visible: true, Label: "当前获得收藏数", Raw: "30.6万"}
		}
	}
	cfg, _ := decodeConfig(json.RawMessage(configJSON))
	c := New(b).collector(cfg)
	c.PollInterval = time.Millisecond
	obs, err := c.Execute(context.Background(), nil)
	if err != nil || !obs.Success || !b.closed || b.reads != 4 || opens != 1 {
		t.Fatalf("reads=%d opens=%d %+v %v", b.reads, opens, obs, err)
	}
	for key, want := range map[string]int64{
		"followers": 12000, "following": 52, "likes_and_collects": 3512000,
		"works": 13000, "total_likes": 3206000, "total_collects": 306000,
	} {
		if obs.Result[key+"_count"] != want || obs.Result[key+"_approximate"] != (key != "following") {
			t.Errorf("incorrect %s: %+v", key, obs.Result)
		}
	}
	if obs.Summary != "测试博主，粉丝 约 1.2万，关注 52，获赞与收藏 约 351.2万，获赞 约 320.6万，收藏 约 30.6万，笔记总数 约 1.3万" {
		t.Fatal(obs.Summary)
	}
}

func TestOptionalPanelTimeout(t *testing.T) {
	b := &browser{}
	b.onSnapshot = func(s *profile.Snapshot, _ string) {
		s.DetailsOpened = b.reads == 2
		s.Metrics["total_likes"] = profile.MetricNode{Matches: 1, Visible: true, Label: "当前获得点赞数", Raw: "--"}
	}
	cfg, _ := decodeConfig(json.RawMessage(configJSON))
	c := New(b).collector(cfg)
	c.PollInterval = time.Millisecond
	c.DetailWait = 3 * time.Millisecond
	obs, err := c.Execute(context.Background(), nil)
	if err != nil || !obs.Success || !b.closed || obs.Result["total_likes_count"] != nil || obs.Result["works_count"] != nil || obs.Result["followers_raw"] != "1万+" {
		t.Fatalf("%+v %v", obs, err)
	}
}

func TestCollectAndRecheck(t *testing.T) {
	b := &browser{}
	obs, err := New(b).Execute(context.Background(), json.RawMessage(configJSON))
	if err != nil || !obs.Success || !b.closed || b.reads != 2 || obs.ResultSets["profile"]["works_count"] != nil || obs.Result["followers_raw"] != "1万+" || obs.Result["observed_at"] == nil {
		t.Fatalf("%+v %v", obs, err)
	}
	b = &browser{loggedOut: true}
	obs, err = New(b).Execute(context.Background(), json.RawMessage(configJSON))
	if err != nil || obs.Success || obs.ErrorCode != "login_required" || !b.closed || len(obs.Result) != 0 {
		t.Fatalf("%+v %v", obs, err)
	}
}

func TestDefaultLoginAndDisplayedPrecision(t *testing.T) {
	cfg, _ := decodeConfig(json.RawMessage(configJSON))
	collector := New(nil).collector(cfg)
	s := sample()
	if _, err := collector.Inspect(s); err == nil {
		t.Fatal("default collection accepted a logged out profile")
	}
	s.AuthState = "logged_in"
	for key, raw := range map[string]string{"followers": "4211", "following": "20", "likes_and_collects": "8993"} {
		node := s.Metrics[key]
		node.Raw = raw
		s.Metrics[key] = node
	}
	got, err := collector.Inspect(s)
	if err != nil || got["followers_count"] != int64(4211) || got["followers_approximate"] != false || got["likes_and_collects_count"] != int64(8993) {
		t.Fatalf("%+v %v", got, err)
	}
	node := s.Metrics["followers"]
	node.Raw = "2.4万"
	s.Metrics["followers"] = node
	got, err = collector.Inspect(s)
	if err != nil || got["followers_approximate"] != true || got["followers_count"] != int64(24000) {
		t.Fatalf("logged-in abbreviated count: %+v %v", got, err)
	}
	collector.VerifyLogin = false
	s.AuthState = "unknown"
	got, err = collector.Inspect(s)
	if err != nil || got["following_approximate"] != true || got["likes_and_collects_approximate"] != true {
		t.Fatalf("unknown login state: %+v %v", got, err)
	}
}
