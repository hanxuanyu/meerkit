package monitor

import (
	"testing"

	"github.com/hanxuanyu/meerkit/sdk"
)

func TestRegisteredDescriptors(t *testing.T) {
	modules, err := sdk.NewProvider(NewModules(nil)...).ListModules()
	expected := map[string]string{"social-media-douyin": "sec_user_id", "social-media-xiaohongshu": "user_id"}
	if err != nil || len(modules) != len(expected) {
		t.Fatalf("%v %v", modules, err)
	}
	for _, d := range modules {
		key, ok := expected[d.Type]
		if !ok || d.Version != "1" || len(d.ResultSets) != 1 || d.ResultSets[0].Key != "profile" || d.Parameters[0].Key != key || !d.Parameters[0].Required {
			t.Fatal(d)
		}
		delete(expected, d.Type)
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
}
