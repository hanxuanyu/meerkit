package statusboard

import (
	"meerkit/internal/core"
	"testing"
)

func TestVisualizationTypes(t *testing.T) {
	for _, valueType := range []string{"boolean", "number", "text"} {
		for _, kind := range []string{"", "status", "stat", "line", "smooth", "step", "area", "bar", "scatter", "bad"} {
			item := core.StatusBoardItem{Source: core.StatusItemSource{ValueType: valueType}, Visualization: core.StatusVisualization{Type: kind}}
			err := NormalizeVisualization(&item)
			valid := kind == "" || kind == "status" || kind == "stat" || (valueType == "number" && kind != "bad")
			if (err == nil) != valid {
				t.Fatalf("%s %s: %v", valueType, kind, err)
			}
		}
	}
}

func TestApproximateSocialCounts(t *testing.T) {
	item := core.StatusBoardItem{Source: core.StatusItemSource{Kind: core.StatusSourceResultField, ResultSet: "profile", Field: "followers_count", ValueType: core.StatusValueNumber}, Thresholds: []core.StatusThreshold{{Level: "success", Label: "正常"}}}
	record := core.MonitorRecord{Result: map[string]any{"profile": map[string]any{"followers_count": 12000.0, "followers_approximate": true}}}
	samples := BuildSamples(item, []core.MonitorRecord{record})
	if !samples[0].Approximate || samples[0].Display != "≈ 12000" || *samples[0].Numeric != 12000 {
		t.Fatal(samples)
	}
}
