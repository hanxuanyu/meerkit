# HTTP API 参考

Meerkit 管理 API 前缀为 `/api/v1`，请求与响应默认使用 JSON。该 API 同时服务仓库内管理界面。

::: tip 已有看板分享链接
将 `/shared/status-board/<token>` 换成 `/api/v1/public/status-board/<token>` 即可用 GET 获取 JSON，无需管理员登录。只做数据展示时，追加 [`?view=latest`](/reference/status-board-api#只读最新值) 可省去历史样本。
:::

## 认证与 CSRF

以下端点无需管理员会话。公共看板使用路径中的分享令牌，浏览器扩展使用配对令牌。

- `GET /healthz`
- `GET /readyz`
- `GET /api/v1/auth/status`
- `POST /api/v1/auth/setup`
- `POST /api/v1/auth/login`
- `GET /api/v1/public/status-board/:token`
- `GET WebSocket /api/v1/browser/extension/ws`，使用扩展配对令牌完成首帧鉴权

`/mcp` 由数据库动态配置 `mcp.enabled` 控制，启用后使用数据库生成的 MCP token 通过 `Authorization: Bearer <token>` 鉴权，不使用管理员会话与 CSRF Token。管理员首次开启 MCP 且不存在有效 MCP token 时，配置更新响应会返回一次新 token 明文。

登录或初始化成功后，服务设置 `meerkit_session` HttpOnly Cookie，并返回：

```json
{
  "csrf_token": "...",
  "expires_at": "2026-09-08T12:00:00Z"
}
```

使用管理员会话调用受保护的接口时，除 `GET`、`HEAD`、`OPTIONS` 外的请求必须同时带 Cookie 和 `X-CSRF-Token`。支持 REST API Token 的接口也可以用 `Authorization: Bearer <token>`，读取需要 `api:read`，写入需要 `api:write`，无需 CSRF Token。

例如，未登录时请求管理看板会收到以下错误响应。

```json
{
  "code": "authentication_required",
  "message": "authentication required"
}
```

## 分页

监控、记录、通知和插件列表使用：

```json
{
  "items": [],
  "page": 1,
  "page_size": 20,
  "total": 0,
  "total_pages": 0
}
```

`page` 和 `page_size` 从 1 开始；插件页大小最多 100，Store 列表也会规范化分页值。

## 认证路由

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/auth/status` | 是否已初始化管理员 |
| POST | `/auth/setup` | 首次设置 `access_key` 与 `confirm` |
| POST | `/auth/login` | 使用 `access_key` 登录 |
| GET | `/auth/session` | 获取 CSRF Token 与过期时间 |
| POST | `/auth/logout` | 注销当前会话 |
| POST | `/auth/change-key` | 使用当前密钥修改密钥并撤销会话 |
| GET | `/auth/tokens` | 查看 API token 元数据。支持 `q`、`page`、`page_size` 查询参数 |
| POST | `/auth/tokens` | 创建 REST 或 MCP token，明文只返回一次 |
| POST | `/auth/tokens/:id/reveal` | 配置允许时重新查看 token 明文 |
| POST | `/auth/tokens/:id/restore` | 恢复已撤销 token |
| DELETE | `/auth/tokens/:id` | 撤销 token |
| DELETE | `/auth/tokens/:id/permanent` | 永久删除 token，不可恢复 |
| GET | `/mcp/tools` | 返回当前 MCP 工具目录、参数 Schema 和服务开关状态 |
| POST / DELETE | `/mcp/debug` | 复用当前管理员登录会话的 MCP 调试传输，仅供控制台使用 |

Token 列表默认按创建时间倒序返回分页结果。`q` 会匹配名称、类型、作用域和 token 提示；`page` 从 1 开始，`page_size` 支持 `10`、`20`、`50`、`100`，不合法值会回退到 20。响应包含 `items`、`page`、`page_size`、`total` 和 `total_pages`。

## 监控与描述器

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/modules` | 当前活动监控模块描述器 |
| GET | `/modules/:type` | 单个模块描述器 |
| GET | `/monitors` | 监控分页列表 |
| POST | `/monitors` | 创建监控 |
| GET | `/monitors/:id` | 监控详情 |
| PATCH/PUT | `/monitors/:id` | 更新监控 |
| DELETE | `/monitors/:id` | 删除监控及关联记录/看板项 |
| POST | `/monitors/:id/run` | 手动执行并保存记录 |
| POST | `/monitors/test` | 校验并执行模块，不保存记录 |
| POST | `/schedules/preview` | 校验 Cron 并返回三次时间 |
| GET | `/monitors/:id/next-runs` | 返回五次计划时间 |
| GET | `/monitors/:id/records` | 记录分页列表 |
| GET | `/monitors/:id/records/:record_id` | 记录及描述器快照 |
| DELETE | `/monitors/:id/records` | 清空监控记录并重置看板趋势状态 |

监控列表查询：`page`、`page_size`、`q`、`module_type`、`status`。状态支持 `enabled`、`disabled`、`triggered`、`healthy`、`waiting`、`unavailable`。

记录查询：`page`、`page_size`、`q`、`status`、`event_type`。

创建监控示例：

```json
{
  "name": "Production API",
  "module_type": "http",
  "schedules": ["*/5 * * * *"],
  "enabled": true,
  "module_config": {
    "url": "https://example.com/health",
    "method": "GET"
  },
  "condition_config": {
    "logic": "ALL",
    "notification_policy": "once",
    "rules": [
      {
        "id": "status-code",
        "field": "response.status_code",
        "source": "current",
        "operator": "not_equals",
        "value_source": "literal",
        "value": "200"
      }
    ]
  },
  "notification_channel_ids": ["builtin-inapp"]
}
```

## 通知

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/notifiers` | 通知器描述器 |
| GET/POST | `/notification-channels` | 列表或创建渠道 |
| GET/PATCH/PUT/DELETE | `/notification-channels/:id` | 渠道详情与管理 |
| POST | `/notification-channels/test` | 测试未保存配置 |
| POST | `/notification-channels/:id/test` | 测试已保存渠道 |
| GET | `/in-app-notifications` | 站内通知分页列表 |
| GET | `/in-app-notifications/unread-count` | 未读数量 |
| GET | `/in-app-notifications/:id` | 通知详情 |
| PATCH | `/in-app-notifications/:id/read` | 标记已读 |
| POST | `/in-app-notifications/read-all` | 全部已读 |
| DELETE | `/in-app-notifications/read` | 删除全部已读 |
| GET WebSocket | `/in-app-notifications/ws` | 实时通知事件 |

站内列表查询：`page`、`page_size`、`q`、`unread=true`。

## 状态看板

**读取看板项的数据请用快照接口**。完整路径为 `GET /api/v1/public/status-board/:token`（分享范围）或 `GET /api/v1/status-board`（管理看板）。默认从 `groups[].items[]` 按 `id` 筛选，取 `current` 和 `samples`。单项详情只返回配置和运行状态。

**只读最新值**时，两个地址都可追加 `?view=latest`，可选 `&item_id=<看板项ID>` 限定一项。响应为扁平的 `items[]`，直接读取 `value`、`display`、`unit` 和 `started_at`。该模式不能与时间范围或抽样参数混用。详见[最新值示例](/reference/status-board-api#只读最新值)。

`started_at` 是执行开始时间，默认按 UTC 返回。两个接口都支持 `timezone=Asia/Shanghai` 或 `timezone=scheduler`，例如 `?view=latest&timezone=Asia/Shanghai`。详见[执行时间与时区](/reference/status-board-api#执行时间与时区)。

[从分享链接读取数据](/reference/status-board-api) · [响应字段](/reference/status-board-api#响应字段) · [管理分享链接](/reference/status-board-api#管理分享链接)

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/status-board` | 按监控分组的完整快照 |
| GET | `/public/status-board/:token` | 仅返回链接授权范围内的只读看板快照 |
| GET/POST | `/status-board/shares` | 列出分享链接或创建分享 |
| PATCH/DELETE | `/status-board/shares/:id` | 更新分享名称和范围或停用链接 |
| POST | `/status-board/shares/:id/restore` | 恢复原链接 |
| DELETE | `/status-board/shares/:id/permanent` | 永久删除已停用的链接 |
| GET | `/status-board/sources?monitor_id=...` | 可选条件与结果来源 |
| PUT | `/status-board/groups/order` | 按 `monitor_ids` 数组保存全部看板分组的顺序 |
| PUT | `/status-board/order` | 按 `monitor_id` 和 `item_ids` 数组保存组内卡片顺序 |
| POST | `/status-board/items` | 创建看板项 |
| GET/PATCH/DELETE | `/status-board/items/:id` | 看板项管理 |
| GET WebSocket | `/status-board/ws` | 新记录和配置变更事件 |

创建项至少需要 `name`、`monitor_id` 和 `source`。`history_limit` 范围为 20 到 200。

调整分组顺序时，按目标顺序提交当前管理看板中每个分组的监控 ID，例如 `{"monitor_ids":["monitor-b","monitor-a"]}`。成功返回 HTTP 204。提交重复、不存在或不完整的分组集合会返回 HTTP 409 和 `invalid_order`，请获取最新快照后重试。

创建和更新支持 `"visualization": {"type": "line"}`。所有来源支持 `status`（默认状态条）和 `stat`（指标卡）。数值来源还支持 `line`、`smooth`、`step`、`area`、`bar`、`scatter`。叠加卡片使用 `overlay`，在 `visualization.series` 指定 2–6 张数值卡片的 `id` 和各自的 `type`（`line`、`bar` 或 `area`）。PATCH 省略 `visualization` 时保留原设置。`grid_width` 为 0 时自动布局，1–12 表示固定列数。

管理与分享快照使用相同的[时间范围与抽样参数](/reference/status-board-api#时间范围与抽样)。省略参数时返回最近执行样本。用 `?range=24h&max_points=300` 读取过去 24 小时每项最多 300 个点，用 `from` 和 `to` 指定自定义时段。

## 插件

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/plugins` | 插件分页与筛选 |
| POST | `/plugins/import` | Multipart 字段 `package` 上传，最多约 260 MiB |
| POST | `/plugins/scan` | 扫描 inbox |
| GET | `/plugins/:id/:version` | 安装与模块描述器详情 |
| POST | `/plugins/:id/:version/trust` | 确认 `fingerprint` |
| POST | `/plugins/:id/:version/enable` | 启用，可传 `confirm_unverified` |
| POST | `/plugins/:id/:version/disable` | 禁用 |
| DELETE | `/plugins/:id/:version` | 卸载 |
| GET | `/plugins/:id/:version/export` | 下载原插件包 |
| GET | `/plugins/:id/:version/logs` | 最近 128 KiB 日志 |
| GET SSE | `/plugins/:id/:version/logs/stream` | 日志快照流 |

插件列表查询：`page`、`page_size`、`q`、`status`、`trust_state`。
每个插件项包含运行时 `online` 字段，用于区分数据库中的启用状态和当前活动进程状态。

## 浏览器自动化

除扩展 WebSocket 外，下列端点都要求管理员会话；写请求还要求 CSRF Token。

MCP 不是 `/api/v1` 管理 API 的包装。它直接复用 `BrowserManager`、Action Catalog、请求校验和 Agent 能力检查，使用方式见[浏览器执行节点](/guide/browser-agent#mcp-接入)。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/browser` | 协议版本、扩展 WebSocket 路径、配对令牌、在线 Agent 和按请求来源识别的 `local_agent_ids` |
| POST | `/browser/pairing-token/rotate` | 生成新令牌并断开全部 Agent |
| GET | `/browser/targets?agent_id=...` | 查询 Agent 的窗口、标签页和分组 |
| GET | `/browser/actions` | 获取后端 Action Catalog |
| POST | `/browser/action` | 执行一个原子 Action |
| POST | `/browser/selector-candidates` | 从目标标签页读取有界 CSS Selector 候选 |
| POST | `/browser/network-captures` | 启动独立网络捕获会话 |
| POST | `/browser/network-captures/:id/stop` | 停止捕获并返回缓存事件 |
| GET WebSocket | `/browser/debug/ws` | 调试页目标变化、Agent 在线状态、网络事件和捕获状态 |
| GET WebSocket | `/browser/extension/ws` | Chrome 扩展执行通道；首帧配对鉴权 |

目标查询响应：

```json
{
  "agent_id": "agent-id",
  "windows": [
    {
      "id": 4,
      "focused": true,
      "type": "normal",
      "tabs": [
        {
          "id": 21,
          "window_id": 4,
          "index": 0,
          "active": true,
          "status": "complete",
          "title": "Meerkit",
          "url": "https://example.com",
          "group_id": -1,
          "group_title": ""
        }
      ]
    }
  ]
}
```

执行 Action：

```json
{
  "timeout_ms": 60000,
  "target": {
    "agent_id": "agent-id",
    "window_id": 4,
    "tab_id": 21
  },
  "action": {
    "id": "query-main",
    "type": "dom.query",
    "params": {
      "selector": "main",
      "max_length": 65536
    }
  }
}
```

`timeout_ms` 默认 60 秒，最小 1 秒、最大 5 分钟。`tab.open` 只能携带可选 `window_id`；`window_required` Action 必须携带 `window_id`，`tab_required` Action 必须携带 `tab_id`。Catalog 同时返回 `sensitive` 和 `destructive` 元数据；成功响应包含 `id`、`type`、`success`、`target`、`duration_ms` 和 Action 特定的 `data`。

服务端会在校验和发送前补齐 Catalog 参数的默认值。`tab.pin`、`tab.mute`、`dom.check` 等状态 Action 使用布尔参数表达正反向操作：省略时采用 Catalog 默认值，显式传入 `false` 可取消固定、取消静音或取消选中，不需要单独的反向 Action。

Selector 候选请求包含 `target`、`queries` 和可选 `limit`。`target.tab_id` 必填；`queries` 为 1 到 16 条 CSS 查询，单条最长 4096 字符；`limit` 省略时为 50，最大 200。响应为 `{items,total,truncated}`，其中每个候选只包含 `selector`、`tag_name`、短文本、白名单属性、`visible` 和 `unique`。该端点用于参数编辑辅助，不执行 Action，也不会加入 Action Catalog。

`page.wait` 支持页面加载、固定时长、元素出现/可见/隐藏，以及页面正文、URL 或标题包含指定文本。`dom.query` 除文本、HTML 和属性外，还返回适用控件的 `value`、`checked`、`disabled`，以及元素可见性和边界矩形。

`page.screenshot` 支持 `png`、`jpeg` 和 `webp`，完整页面通过 `full_page: true` 开启。图片位于 `data.data_url`，并返回 `format`、`full_page` 和估算的 `size_bytes`。扩展 WebSocket 会自动分块传输大结果，HTTP API 对调用方仍返回一个完整 JSON 响应；结果超过 60 MiB 时当前请求失败。

56 个 Action 的目标模式、参数默认值、范围、标记和 `data` 字段见[浏览器 Action 参考](/reference/browser-actions)。

启动捕获：

```json
{
  "target": {
    "agent_id": "agent-id",
    "window_id": 4,
    "tab_id": 21
  },
  "disable_cache": true,
  "rules": [
    {
      "id": "api",
      "url_contains": "/api/",
      "resource_type": "XHR",
      "max_body_bytes": 262144
    }
  ]
}
```

规则数量为 1 到 32，`max_body_bytes` 最大 1048576。`disable_cache` 为 `true` 时，扩展会在捕获期间通过 CDP 禁用目标标签页缓存；同一标签页上的多个捕获采用引用计数，最后一个要求禁用缓存的捕获停止后才恢复。响应返回 `id`、固定目标、`running` 状态和开始时间。停止响应格式为：

```json
{
  "session": {
    "id": "capture-id",
    "target": { "agent_id": "agent-id", "window_id": 4, "tab_id": 21 },
    "status": "stopped",
    "count": 3
  },
  "events": []
}
```

调试 WebSocket 连接后先发送 `{"type":"connected","captures":[]}`，随后发送：

- `browser.targets.changed`：Agent、窗口、标签页或分组变化。
- `browser.network`：单条网络结果，`payload.session_id` 标识捕获。
- `browser.network.status`：会话启动、停止或错误状态。

客户端必须按 `session_id` 过滤捕获事件，并在断线后重新获取 HTTP 快照。服务端每 20 秒发送 Ping。Chrome 扩展 WebSocket 的信封与配对握手见[浏览器自动化架构](/development/browser-automation#chrome-websocket-协议)。

## 系统与配置

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/system` | 监听、保留周期和时区摘要 |
| GET | `/system/config` | 启动配置来源与运行时配置元数据 |
| PATCH | `/system/config/runtime/:type` | 按路径或整类更新，使用 `version` |
| POST | `/system/config/runtime/:type/reset` | 恢复一类默认值 |
| POST | `/system/config/runtime/reset` | 恢复全部默认值 |
| GET | `/system/logs?source=business|access` | 最近 128 KiB 日志 |
| GET SSE | `/system/logs/stream?source=...` | 日志快照流 |

按路径更新运行时配置：

```json
{
  "version": 1,
  "path": "scheduler.max_concurrency",
  "value": 24
}
```

版本冲突返回 HTTP 409 和 `config_version_conflict`。

## 实时连接

管理 WebSocket 只允许无 Origin、与请求 Host 相同的 Origin或本地开发 Origin；不同端点按自身周期发送 Ping。扩展 WebSocket 额外允许 `chrome-extension://` Origin，并要求首帧配对。SSE 日志流每秒检查快照，15 秒发送 heartbeat，并设置 `X-Accel-Buffering: no`。
