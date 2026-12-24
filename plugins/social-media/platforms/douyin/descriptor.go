package douyin

import (
	"github.com/hanxuanyu/meerkit/plugins/social-media/metrics"
	"github.com/hanxuanyu/meerkit/sdk"
)

func (m *Module) Descriptor() sdk.ModuleDescriptor {
	fields := []sdk.ResultFieldDescriptor{
		{Name: "platform", Label: "平台", Type: "string", Operators: metrics.StringOperators()},
		{Name: "account_id", Label: "主页标识", Type: "string", Operators: metrics.StringOperators()},
		{Name: "nickname", Label: "昵称", Type: "string", Operators: metrics.StringOperators()},
		{Name: "handle", Label: "抖音号", Type: "string", Operators: metrics.StringOperators()},
		{Name: "profile_url", Label: "主页地址", Type: "string", Operators: metrics.StringOperators()},
		{Name: "observed_at", Label: "采样时间", Type: "string", Format: "datetime", Operators: metrics.StringOperators()},
		{Name: "duration_ms", Label: "执行耗时", Type: "number", Unit: "ms", Operators: []string{"gt", "gte", "lt", "lte"}},
	}
	for _, metric := range []struct{ key, label, unit string }{
		{"followers", "粉丝数", "人"}, {"works", "作品总数", "个"},
		{"total_likes", "累计获赞", "次"}, {"following", "关注数", "人"},
	} {
		fields = append(fields, metrics.Fields(metric.key, metric.label, metric.unit)...)
	}
	legacy := make([]sdk.FieldDescriptor, 0, len(fields))
	for _, field := range fields {
		legacy = append(legacy, sdk.FieldDescriptor{Name: field.Name, Label: field.Label, Type: field.Type, Operators: field.Operators})
	}
	return sdk.ModuleDescriptor{
		Type: ModuleType, Version: "1", ConfigVersion: "1", ResultSchemaVersion: "1",
		Name: "抖音账号数据", Description: "通过浏览器读取粉丝、作品、获赞和关注计数，缩略计数保留原文与约数标记。可关闭登录状态验证以采集公开数据。",
		ListSummary: &sdk.ModuleListSummaryDescriptor{Fields: []string{"sec_user_id"}, Separator: " · "},
		ConfigSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"sec_user_id"},
			"properties": map[string]any{
				"sec_user_id":     map[string]any{"type": "string", "minLength": 1, "maxLength": 512, "pattern": `^[A-Za-z0-9_-]+$`, "not": map[string]any{"const": "self"}},
				"agent_id":        map[string]any{"type": "string", "maxLength": 256},
				"timeout_seconds": map[string]any{"type": "integer", "default": 60, "minimum": 5, "maximum": 180},
				"capture_mode":    map[string]any{"type": "string", "default": "background_tab", "enum": []string{"background_tab", "popup"}},
				"verify_login":    map[string]any{"type": "boolean", "default": true},
			},
		},
		Parameters: []sdk.ParameterDescriptor{
			{Key: "sec_user_id", Label: "抖音主页标识", Type: sdk.ParameterString, Required: true, Order: 10, FullWidth: true, Placeholder: "MS4wLjAB…", Description: "复制主页 URL 中 /user/ 后的完整标识，不包含问号后的参数。请勿填写显示抖音号、完整 URL 或 self。"},
			{Key: "agent_id", Label: "浏览器节点 ID", Type: sdk.ParameterString, Order: 20, Description: "可选。填写浏览器节点 ID，留空由宿主选择在线节点。开启登录验证时需先在浏览器中手动登录抖音。"},
			{Key: "timeout_seconds", Label: "采集超时", Type: sdk.ParameterInteger, Default: 60, Minimum: sdk.Float64(5), Maximum: sdk.Float64(180), Unit: "秒", Order: 30},
			{Key: "capture_mode", Label: "采集方式", Type: sdk.ParameterList, Default: "background_tab", Options: []sdk.ParameterOption{{Value: "background_tab", Label: "后台标签页"}, {Value: "popup", Label: "独立弹窗"}}, Order: 40, Description: "后台标签页保持当前页面不变。独立弹窗便于查看采集过程，结束后自动关闭。"},
			{Key: "verify_login", Label: "验证登录状态", Type: sdk.ParameterBoolean, Default: true, Order: 50, Description: "默认开启。关闭后不检查登录弹窗、登录入口或登录头像，仅采集页面可见的公开数据。仍检查验证码、账号身份和数据完整性。"},
		},
		Fields: legacy, ResultSchema: metrics.Schema(fields),
		ResultSets: []sdk.ResultSetDescriptor{{Key: "profile", Label: "账号数据", Fields: fields}},
	}
}
