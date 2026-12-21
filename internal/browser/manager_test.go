package browser

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestSelectAgentPrefersRequestSourceIP(t *testing.T) {
	connectedAt := time.Unix(100, 0).UTC()
	manager := &Manager{agents: map[string]*agentConnection{
		"remote": {clientIP: "203.0.113.10", info: AgentInfo{ID: "remote", ConnectedAt: connectedAt}},
		"local":  {clientIP: "198.51.100.20", info: AgentInfo{ID: "local", ConnectedAt: connectedAt.Add(time.Minute)}},
	}}

	if got := manager.selectAgent("", "198.51.100.20"); got == nil || got.info.ID != "local" {
		t.Fatalf("selectAgent() chose %v, want source-matching local agent", got)
	}
	if got := manager.selectAgent("remote", "198.51.100.20"); got == nil || got.info.ID != "remote" {
		t.Fatalf("explicit agent selection = %v, want remote", got)
	}
	agents := manager.AgentsForClient("198.51.100.20")
	if len(agents) != 2 || agents[0].ID != "local" {
		t.Fatalf("AgentsForClient() order = %+v, want local agent first", agents)
	}
}

func TestSelectAgentUsesStableFallbackWhenNoSourceMatch(t *testing.T) {
	connectedAt := time.Unix(100, 0).UTC()
	manager := &Manager{agents: map[string]*agentConnection{
		"later":   {clientIP: "203.0.113.20", info: AgentInfo{ID: "later", ConnectedAt: connectedAt.Add(time.Minute)}},
		"earlier": {clientIP: "203.0.113.10", info: AgentInfo{ID: "earlier", ConnectedAt: connectedAt}},
	}}

	if got := manager.selectAgent("", "192.0.2.5"); got == nil || got.info.ID != "earlier" {
		t.Fatalf("selectAgent() chose %v, want earliest connected fallback", got)
	}
	if got := manager.selectAgent("", ""); got == nil || got.info.ID != "earlier" {
		t.Fatalf("selectAgent() without source chose %v, want earliest connected fallback", got)
	}
}

func TestClientIPNormalizesForwardedAddress(t *testing.T) {
	request := httptest.NewRequest("GET", "http://localhost", nil)
	request.RemoteAddr = "192.0.2.10:1234"
	request.Header.Set("X-Forwarded-For", "198.51.100.7, 192.0.2.10")
	if got := ClientIP(request); got != "198.51.100.7" {
		t.Fatalf("ClientIP() = %q, want forwarded address", got)
	}
}
