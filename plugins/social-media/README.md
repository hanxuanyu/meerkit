# 社交媒体数据监控

[English](README.en.md) · [页面调研记录](../../docs/development/social-media-monitor-research.md)

插件 `meerkit.social-media` 提供 `social-media-douyin` 和 `social-media-xiaohongshu` 两个模块。两者通过 Meerkit 浏览器扩展读取渲染后的主页，共用临时页面管理、身份复核和计数换算逻辑。

## 小红书模块

从 0.4.0 起，选择「小红书账号数据」，复制博主主页 `https://www.xiaohongshu.com/user/profile/{user_id}` 中的 24 位十六进制标识。请去掉查询参数，勿填写完整链接或资料中的小红书号。

```json
{
  "user_id": "0123456789abcdef01234567",
  "verify_login": true
}
```

自 0.4.2 起默认开启「验证登录状态」，请先在所选浏览器手动登录小红书。未登录时采集失败，状态未知时等待确认，超时后失败。旧配置省略 `verify_login` 时采用新默认值。已保存为 `false` 的任务仍允许公开采集，如需防止登录失效后写入约数，请将其改为 `true`。

默认使用后台临时标签页。浏览器节点 `agent_id`、采集方式 `capture_mode` 和超时 `timeout_seconds` 与下方抖音模块相同。出现验证码时采集失败。

结果集 `profile` 包含昵称、小红书号、主页标识、主页地址、采样时间和执行耗时。计数可用于条件和看板，例如 `profile.followers_count`。

| 字段 | 含义 |
| --- | --- |
| `followers_count`、`following_count` | 粉丝数、关注数 |
| `likes_and_collects_count` | 主页「获赞与收藏」合计，直接读取页面原值 |
| `total_likes_count` | 统计弹窗中的「当前获得点赞数」 |
| `total_collects_count` | 统计弹窗中的「当前获得收藏数」 |
| `works_count` | 「笔记」页签的明确总数，或统计弹窗中的「当前发布笔记数」 |

从 0.5.0 起，模块确认主页身份及登录状态后，在临时采集页点击一次「获赞与收藏」查看统计。弹窗加载等待上限为 2 秒，受采集总超时限制。明细不可用时省略对应字段，主页计数仍可正常返回。合计数和各分项可能分别取整，模块不会用合计数推算分项。

各计数同时保留 `_raw` 原文及 `_approximate` 约数标记。仅在确认登录且页面展示完整整数时将约数标记设为 `false`。登录后仍可能显示 `2.4万` 等缩略值，按约数记录为 `24000`。允许公开采集时，未确认登录的所有计数均标记为约数，`1万+` 按下限记录为 `10000`。

例如，粉丝显示 `1.2万` 时，摘要显示「粉丝 约 1.2万」，`followers_count` 为 `12000`，`followers_approximate` 为 `true`。完整整数 `12000` 在确认登录后保留整数精度。监控趋势时，小于页面显示精度的变化可能无法观测。

页面未提供笔记总数时省略全部 `works_*` 字段，不读取笔记列表。粉丝、关注或获赞与收藏缺失时会等待至超时，避免写入虚假的零值。

## 抖音模块

采集粉丝数、作品总数、累计获赞和关注数，同时返回昵称、抖音号、主页地址和采样时间。调度、历史记录、条件判断和通知使用 Meerkit 宿主已有能力。

通过 Meerkit 浏览器扩展操作已连接的 Chrome，仅读取渲染后的 DOM。不会读取 Cookie、本地存储、框架内部状态或调用抖音数据接口，也不会自动登录或处理验证码。

### 配置

```json
{
  "sec_user_id": "MS4wLjAB…完整主页标识…",
  "agent_id": "浏览器节点 ID",
  "capture_mode": "background_tab",
  "verify_login": true,
  "timeout_seconds": 60
}
```

| 参数 | 必填 | 说明 |
| --- | --- | --- |
| `sec_user_id` | 是 | 主页 URL 中 `/user/` 后的完整标识，去掉查询参数。示例中的省略号需要替换为真实标识 |
| `agent_id` | 否 | 浏览器节点 ID，留空由宿主选择在线节点。多浏览器场景建议明确指定节点，开启登录验证时需先手动登录 |
| `capture_mode` | 否 | 自 0.2.0 起，可选默认的后台标签页 `background_tab` 或独立弹窗 `popup` |
| `verify_login` | 否 | 自 0.3.0 起支持，默认 `true`。设置为 `false` 后不检查登录弹窗、顶部登录入口和登录头像，可采集未登录时展示的公开数据 |
| `timeout_seconds` | 否 | 包含浏览器查询、导航和渲染等待的总超时，默认 60 秒，范围 5–180 秒 |

主页地址由 `https://www.douyin.com/user/` 和 `sec_user_id` 拼接。显示的抖音号与此标识不同，不能互相替代。配置不接受完整 URL、`self` 或查询参数。

### 采集流程

1. 查询目标浏览器，按配置创建后台临时标签页或独立弹窗。后台标签页不主动切换焦点，标签栏仍可见。弹窗初始尺寸为 1180 × 900，打开时可能获得焦点。
2. 打开指定博主的精简主页地址。
3. 根据 `verify_login` 决定是否检查可见登录弹窗、顶部登录入口以及当前登录者头像链接。
4. 在超时内轮询唯一且可见的资料和统计节点，等待所有计数为有效数字，再次确认账号身份，并按配置验证登录。
5. 返回同一次成功快照中的全部字段，在结束后尝试关闭本次新建的标签页或弹窗。

两种方式都使用所选浏览器的登录状态，均不提供完全隐藏的窗口。成功、失败、取消后都会尝试清理新建目标。清理使用独立的 5 秒超时，浏览器断连时可能遗留临时页面。请勿把其他标签页移入采集弹窗，清理时会关闭整个弹窗。

默认开启登录验证，可见登录弹窗或顶部“登录”入口会使本次任务立即失败，即使公开页面已展示计数。登录状态无法确认时继续等待，超时后失败。采集公开数据可关闭界面中的“验证登录状态”，或配置 `"verify_login": false`。旧配置省略此参数时继续验证登录。

两种配置都要求资料和全部计数完整可见，数值为空时继续等待，超时后失败。关闭登录验证不会关闭弹窗或绕过验证码，若弹窗使数据无法读取仍会失败。遇到验证码或风控提示需要手动处理。失败以 `success=false` 和结构化错误码返回，不输出成功的零值，也不替换宿主保存的上一次成功记录。

### 结果

结果集为 `profile`，以下字段同时出现在兼容的平面 `result` 中。宿主条件可引用 `profile.followers_count` 等路径。

| 计数前缀 | 含义 |
| --- | --- |
| `followers` | 粉丝数 |
| `works` | 作品总数，读取作品页签的统计值 |
| `total_likes` | 累计获赞 |
| `following` | 关注数 |

每项计数提供 `_count`、`_raw`、`_approximate` 三个字段。例如页面显示 `1.2万` 时得到以下结果。

```json
{
  "followers_count": 12000,
  "followers_raw": "1.2万",
  "followers_approximate": true
}
```

支持整数、逗号分组整数和 `万`、`亿`、`w`、`W` 缩略值。带单位时始终标记为约数，换算值不代表精确人数。普通整数标记为非缩略值，也不保证平台数据的实时性。所有平台计数字段共用该处理，包括粉丝数。当前尚未拿到过万粉丝账号的真实 DOM 样本，实际显示形式待后续账号验证。

其他字段包括 `platform`、`account_id`、`nickname`、`handle`、`profile_url`、`observed_at` 和 `duration_ms`。时间使用 UTC RFC 3339。昵称保留页面通过图片 `alt` 展示的 emoji。

作品总数来自页签，首屏作品卡片数量不能代替总数。当前不抓取作品列表、评论、播放量或其他详情指标。

## 失败原因

| 错误码 | 含义 |
| --- | --- |
| `invalid_config` | 配置无效 |
| `browser_unavailable` | 浏览器桥接不可用、节点离线或节点不匹配 |
| `browser_action_failed` | 导航、DOM 执行等浏览器操作失败 |
| `invalid_browser_response` | 浏览器响应格式或新建窗口、标签页目标无效 |
| `login_required` | 开启登录验证时，未登录或登录失效 |
| `login_state_unknown` | 开启登录验证时，截止时间前无法确认登录状态 |
| `page_blocked` | 出现验证或风控提示 |
| `identity_mismatch` | 最终页面地址与配置账号不一致 |
| `data_not_ready` | 资料或计数在超时前未就绪，或 DOM 结构发生变化 |
| `timeout` / `canceled` | 任务超时或被宿主取消 |

## 开发与验证

```bash
go test ./plugins/social-media/...
node --test plugins/social-media/platforms/*/snapshot.test.mjs
go build -o /tmp/meerkit-social-media-plugin ./plugins/social-media
go run ./cmd/plugincheck \
  --manifest plugins/social-media/meerkit-plugin.yaml \
  --artifact /tmp/meerkit-social-media-plugin \
  --suite plugins/social-media/conformance.json
go run ./cmd/pluginpack --plugin plugins/social-media --output dist/plugins --targets current
```

源码已加入 `go.work`。开发模式宿主在启动时按源码插件清单发现并构建此插件，正式版本需导入打包产物并按宿主信任流程启用。

真实浏览器测试为显式启用，默认跳过。设置 `MEERKIT_TEST_MCP_URL` 和 `MEERKIT_TEST_DOUYIN_SEC_USER_ID` 后运行 `go test -v ./plugins/social-media/platforms/douyin -run '^TestLiveMCP$'`。启用鉴权时通过 `MEERKIT_TEST_MCP_TOKEN` 传入令牌，可用 `MEERKIT_TEST_BROWSER_AGENT_ID` 指定浏览器。设置 `MEERKIT_TEST_CAPTURE_MODE=popup` 可验证独立弹窗，设置 `MEERKIT_TEST_VERIFY_LOGIN=false` 可验证关闭登录检查的采集流程。测试会使用实际采集模块，通过 Streamable HTTP MCP 创建并清理临时页面，需要扩展在线，默认要求抖音已登录。令牌只用于本地调试，不属于监控配置。

小红书实测使用相同的 MCP 环境变量，将抖音标识换为 `MEERKIT_TEST_XIAOHONGSHU_USER_ID`，运行 `go test -count=1 -v ./plugins/social-media/platforms/xiaohongshu -run '^TestLiveMCP$'`。默认要求小红书已登录。

DOM 夹具测试覆盖已观察到的页面结构，平台改版后仍需结合真实页面调整选择器。
