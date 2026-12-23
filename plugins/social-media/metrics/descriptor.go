package metrics

import "github.com/hanxuanyu/meerkit/sdk"

func StringOperators() []string {
	return []string{"equals", "not_equals", "contains", "not_contains", "regex", "changed"}
}

func Fields(key, label, unit string) []sdk.ResultFieldDescriptor {
	return []sdk.ResultFieldDescriptor{
		{Name: key + "_count", Label: label, Type: "number", Unit: unit, Operators: []string{"equals", "gt", "gte", "lt", "lte", "changed"}, Description: "页面缩略计数按单位换算，是否为约数见对应 approximate 字段。"},
		{Name: key + "_raw", Label: label + "原文", Type: "string", Operators: StringOperators()},
		{Name: key + "_approximate", Label: label + "为约数", Type: "boolean", Operators: []string{"is_true", "is_false", "changed"}},
	}
}

func Schema(fields []sdk.ResultFieldDescriptor) map[string]any {
	properties := make(map[string]any, len(fields))
	for _, field := range fields {
		property := map[string]any{"type": field.Type}
		if field.Type == "number" {
			property["minimum"] = 0
			property["maximum"] = MaxCount
		}
		properties[field.Name] = property
	}
	// Fields are absent on failure, so a failed observation never fabricates zeros.
	return map[string]any{"type": "object", "additionalProperties": false, "properties": properties}
}
