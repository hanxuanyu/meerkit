package monitor

import (
	"github.com/hanxuanyu/meerkit/sdk"
	"testing"
)

func TestRegisteredDescriptors(t *testing.T) {
	modules, err := sdk.NewProvider(NewModules(nil)...).ListModules()
	if err != nil || len(modules) != 1 {
		t.Fatalf("%v %v", modules, err)
	}
	d := modules[0]
	if d.Type != "social-media-douyin" || d.Version != "1" || len(d.ResultSets) != 1 || d.ResultSets[0].Key != "profile" {
		t.Fatal(d)
	}
	properties := d.ResultSchema["properties"].(map[string]any)
	if len(properties) != len(d.ResultSets[0].Fields) {
		t.Fatal("descriptor/schema mismatch")
	}
	for _, field := range d.ResultSets[0].Fields {
		property, ok := properties[field.Name].(map[string]any)
		if !ok || property["type"] != field.Type {
			t.Fatal(field)
		}
	}
}
