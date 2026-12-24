package api

import (
	"net/url"
	"testing"
	"time"
)

func TestStatusBoardWindow(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		query    string
		duration time.Duration
		invalid  bool
	}{
		{"", 0, false}, {"range=recent", 0, false}, {"range=1h", time.Hour, false}, {"range=6h", 6 * time.Hour, false}, {"range=24h", 24 * time.Hour, false}, {"range=7d", 7 * 24 * time.Hour, false}, {"range=30d", 30 * 24 * time.Hour, false}, {"range=90d", 90 * 24 * time.Hour, false},
		{"range=12h", 12 * time.Hour, false}, {"range=3d", 3 * 24 * time.Hour, false}, {"range=14d", 14 * 24 * time.Hour, false},
		{"range=custom&from=2026-12-20T12:00:00Z&to=2026-12-21T12:00:00Z", 24 * time.Hour, false},
		{"from=2026-12-20T12:00:00Z&to=2026-12-21T12:00:00Z&max_points=1000", 24 * time.Hour, false},
		{"range=bad", 0, true}, {"range=24h&max_points=19", 0, true}, {"range=24h&max_points=1001", 0, true}, {"range=24h&max_points=x", 0, true},
		{"range=24h&from=2026-12-20T12:00:00Z", 0, true}, {"range=recent&to=2026-12-21T12:00:00Z", 0, true},
		{"range=custom", 0, true}, {"range=custom&from=bad&to=bad", 0, true},
		{"range=custom&from=2026-12-21T12:00:00Z&to=2026-12-20T12:00:00Z", 0, true},
		{"range=custom&from=2026-01-01T12:00:00Z&to=2026-12-21T12:00:00Z", 0, true},
		{"range=custom&from=2026-12-21T12:00:00Z&to=2026-12-22T12:00:00Z", 0, true},
	} {
		t.Run(tc.query, func(t *testing.T) {
			query, _ := url.ParseQuery(tc.query)
			got, err := parseStatusBoardWindow(query, now)
			if (err != nil) != tc.invalid {
				t.Fatalf("%+v %v", got, err)
			}
			if tc.invalid {
				return
			}
			if tc.duration == 0 {
				if got != nil {
					t.Fatal(got)
				}
				return
			}
			if got == nil || got.To.Sub(got.From) != tc.duration {
				t.Fatal(got)
			}
		})
	}
}
