package metrics

import (
	"strings"
	"testing"
)

func TestParseCount(t *testing.T) {
	for _, tc := range []struct {
		raw    string
		value  int64
		approx bool
	}{
		{"0", 0, false}, {"5000", 5000, false}, {" 1,234,567 ", 1234567, false},
		{"1万", 10000, true}, {"1.2万", 12000, true}, {"6.8万", 68000, true},
		{"0.0001万", 1, true}, {"1.2345万", 12345, true}, {"1.2亿", 120000000, true},
		{"1.5w", 15000, true}, {"2.1W", 21000, true}, {"9007199254740991", MaxCount, false},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := ParseCount(tc.raw)
			if err != nil || got.Value != tc.value || got.Approximate != tc.approx || got.Raw != strings.TrimSpace(tc.raw) {
				t.Fatalf("ParseCount(%q) = %+v, %v", tc.raw, got, err)
			}
			result := map[string]any{}
			got.AddTo(result, "followers")
			if result["followers_count"] != tc.value || result["followers_raw"] != got.Raw || result["followers_approximate"] != tc.approx {
				t.Fatal(result)
			}
		})
	}
}

func TestParseCountRejectsInvalid(t *testing.T) {
	for _, raw := range []string{"", "--", "-1", "+1", "01", "1.2", "1,23", "1,2345", "0,000", "1e4", "NaN", "Inf", "1万+", "1.2 万", "1.00001万", "9007199254740992", "999999999999999999999999999999亿", strings.Repeat("1", 129)} {
		t.Run(raw, func(t *testing.T) {
			if _, err := ParseCount(raw); err == nil {
				t.Fatalf("accepted %q", raw)
			}
		})
	}
}
