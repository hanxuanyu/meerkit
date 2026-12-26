# 分享看板 API

已有分享链接时，把路径中的 `/shared/status-board/` 换成 `/api/v1/public/status-board/`，保留域名、端口和末尾的分享令牌。用 **GET** 请求新地址，即可获得分享页使用的 JSON 快照。无需登录、Cookie 或 `Authorization` 请求头。

| 用途 | 地址示例 |
| --- | --- |
| 在浏览器中查看 | `https://monitor.example.com/shared/status-board/<token>` |
| [只读最新值](#只读最新值) | `https://monitor.example.com/api/v1/public/status-board/<token>?view=latest` |
| [按北京时间读取最新值](#执行时间与时区) | `https://monitor.example.com/api/v1/public/status-board/<token>?view=latest&timezone=Asia/Shanghai` |
| 只读一张卡片的最新值 | `https://monitor.example.com/api/v1/public/status-board/<token>?view=latest&item_id=<id>` |
| 读取最近执行数据 | `https://monitor.example.com/api/v1/public/status-board/<token>` |
| 读取过去 24 小时 | `https://monitor.example.com/api/v1/public/status-board/<token>?range=24h&max_points=300` |

把 `<token>` 替换为分享链接最后一段，区分大小写，末尾不要加斜杠。若需要读取未分享的卡片，见[读取管理看板](#管理看板)。

::: warning 分享链接就是只读凭据
任何持有链接的人都能查询分享范围内的当前值和已保留的历史样本，包括样本原始值。分享前请检查字段内容。使用 HTTPS，避免把完整链接写入公开代码、工单或访问日志。只需要几项指标时，建议按单项分享。
:::

## 从链接读取数据

以下示例使用 Bash、curl 和 jq，请在同一个终端依次运行。先在「状态看板 → 分享 → 共享链接管理」复制有效链接，用它替换 `SHARE_URL` 的示例地址。已经收到链接的调用方可以直接使用。

```bash
set -o pipefail
SHARE_URL='https://monitor.example.com/shared/status-board/<token>'
API=$(printf '%s' "$SHARE_URL" | sed 's|/shared/status-board/|/api/v1/public/status-board/|')
curl -fsS "$API?view=latest" | jq .
```

## 只读最新值

大屏、桌面小组件和定时轮询可以使用 `?view=latest`。响应只有一层 `items` 数组，每张普通卡片对应一个对象，按看板顺序排列。每个相关监控只读取最近一次执行，同组卡片共用这条记录。响应省略历史、图表配置和分组嵌套。

```json
{
  "items": [
    {
      "id": "item-followers",
      "name": "粉丝数",
      "monitor_id": "monitor-account",
      "monitor_name": "示例账号",
      "value": 12300,
      "display": "≈ 12300",
      "unit": "人",
      "level": "success",
      "started_at": "2026-09-08T02:00:00Z",
      "approximate": true
    }
  ]
}
```

### 列出所有读数

沿用上面的 `API`。以下命令每行输出监控名、看板项 ID、卡片名、显示值、单位和执行时间。卡片可以重名、移动或改名，脚本应使用第二列的 ID。

```bash
curl -fsS "$API?view=latest" | jq -r '
  .items[] | [.monitor_name, .id, .name, .display, (.unit // ""),
              (.started_at // "-")] | @tsv'
```

### 只读取一张卡片

指定 `item_id` 后服务端只返回匹配的卡片，响应仍为 `{"items":[...]}`。下面的例子直接输出带单位的显示文本，如 `≈ 12300 人`。

```bash
ITEM_ID='item-followers'
curl -fsS -G "$API" --data-urlencode 'view=latest' --data-urlencode "item_id=$ITEM_ID" |
  jq -er '.items[] | if .value == null then .display else [.display, .unit] | map(select(. != null)) | join(" ") end'
```

如果只需要一个数字，读取 `value`。下面的命令保留零值，缺少卡片或没有数值时返回非零退出码。

```bash
curl -fsS -G "$API" --data-urlencode 'view=latest' --data-urlencode "item_id=$ITEM_ID" |
  jq -er '.items[].value | numbers'
```

| 情况 | 返回内容 |
| --- | --- |
| 需要展示 | 读取 `display` 和可选的 `unit`。按 `level` 设置状态颜色，按 `started_at` 判断数据是否过期 |
| 需要计算 | `value` 是数值、布尔原值或文本原值，保留 `0`、`false` 和空字符串。布尔反转作用于 `display` 和 `level`。有 `approximate=true` 时数值为约数 |
| 还没有执行记录 | `value=null`、`display="暂无记录"`、`level="unknown"`，省略 `started_at` |
| 最近一次执行缺少该字段或取值无效 | `value=null`、`display="未知"`，保留本次执行时间，不回退到上一次有效值 |
| ID 不存在、超出分享范围或指向叠加卡片 | HTTP 200 和 `{"items":[]}`。叠加卡片没有独立读数，请查询已分享的来源项 |

`view=latest` 也适用于管理接口 `GET /api/v1/status-board?view=latest`，仍需管理权限。两种接口均不支持在最新值模式下混用 `range`、`from`、`to` 或 `max_points`。`item_id` 只在最新值模式下可用，限一个非空 ID。需要多个值时，可一次获取全部最新值再筛选。

::: tip 展示范围与授权
`view=latest` 和 `item_id` 仅控制本次查询。持有分享链接的人仍可以去掉这些参数，读取分享范围内的历史数据。
:::

## 执行时间与时区

`started_at` 是监控开始执行的时间。默认使用 UTC，末尾的 `Z` 表示零时区。看板页面和执行记录页会按浏览器本地时区显示。在北京时间下，`2026-12-26T08:50:00.452832Z` 和 `2026-12-26T16:50:00.452832+08:00` 是同一时刻。

直接展示 API 中的时间时，可以用 `timezone` 指定响应时区。分享和管理接口的最新值、完整快照都支持该参数。

```bash
# 直接获取带北京时间偏移的执行开始时间
curl -fsS "$API?view=latest&timezone=Asia/Shanghai" |
  jq -r '.items[] | [.name, .display, (.started_at // "暂无记录")] | @tsv'

# 完整快照的时间跟随宿主的调度时区
curl -fsS "$API?range=24h&timezone=scheduler" | jq .
```

| 参数 | 效果 |
| --- | --- |
| 省略 `timezone` | `started_at` 和 `generated_at` 以 UTC 返回，自定义查询区间保留传入的时区偏移 |
| `timezone=Asia/Shanghai` | 按北京时间显示，也可使用宿主支持的其他 IANA 时区名称 |
| `timezone=scheduler` | 使用 `scheduler.timezone` 的当前值。若配置为 `Local`，取宿主进程所在的本地时区，可能与浏览器不同 |
| `timezone=UTC` | 显式按 UTC 输出，包括查询区间的起止时间 |

时区转换只影响样本的 `started_at`、分享快照的 `generated_at` 和 `window.from`、`window.to` 的表示方式。自定义查询仍须在 `from` 和 `to` 中写明时区。客户端解析带 `Z` 或 `+08:00` 的时间戳后，避免再手动加 8 小时。

对照页面时请区分以下时间。

- **执行记录的开始时间**对应 `started_at`。最新值取最近一条已写入的执行记录，正在运行的任务要等本次记录保存后才可见。
- **总览的最近执行时间**来自 `runtime_state.last_run_at`，记录的是执行结束时间 `finished_at`，可能比开始时间晚几秒。
- **分享页的更新时间**来自 `generated_at`，每次请求时重新生成。查询历史区间时，`current.started_at` 取该区间内最后一次执行的开始时间。

## 读取完整快照

省略 `view` 时，接口按监控分组返回 `groups[].items[]`。如需同一张卡片的当前样本、历史和图表配置，沿用前面的 `API` 和 `ITEM_ID`，在客户端按 ID 筛选。

```bash
curl -fsS "$API" | jq -e --arg id "$ITEM_ID" '
  .groups[].items[] | select(.id == $id)
  | {id, name, unit, current, samples, visualization}'
```

### 读取历史曲线

沿用上面的 `API` 与 `ITEM_ID`。以下命令返回最近 24 小时的样本，按执行时间从早到晚排列。保留时间戳和约数标记，便于画图或做后续计算。

```bash
curl -fsS "$API?range=24h&max_points=300" | jq -e --arg id "$ITEM_ID" '
  .groups[].items[] | select(.id == $id)
  | {id, name, sample_count, sampled,
     points: [.samples[] | {started_at, numeric, raw_value, display, level,
                            approximate: (.approximate // false)}]}'
```

只查询某一天的部分时段时，用 `--data-urlencode` 编码时区偏移中的 `+`，避免服务器把它解读为空格。请换成实际有记录的时间段。

```bash
curl -fsS -G "$API" \
  --data-urlencode 'range=custom' \
  --data-urlencode 'from=2026-09-08T08:00:00+08:00' \
  --data-urlencode 'to=2026-09-08T10:00:00+08:00' \
  --data-urlencode 'max_points=500' | jq .
```

## 时间范围与抽样

以下参数适用于分享和管理看板的完整快照。分享页面中临时选择的时间范围不会写入分享链接，调用方需自行传入。

| 参数 | 取值与含义 |
| --- | --- |
| 不传参数或 `range=recent` | 取每项最近 `history_limit` 次执行，默认 60，范围 20–200。此模式忽略 `max_points`，响应省略 `window` |
| `range` 预设 | `1h`、`6h`、`12h`、`24h`、`3d`、`7d`、`14d`、`30d`、`90d`，从服务端当前时间往前滚动 |
| `from`、`to` | 一起传入 RFC 3339 时间戳，可指定 `range=custom` 或省略 `range`。按执行开始时间筛选，包含两端。结束须晚于开始，跨度最多 90 天，结束时间请使用当前或过去的时间 |
| `max_points` | 时间模式每项最多返回的样本数，整数 20–1000，默认 500。不能用它把最近执行模式缩减到一个点 |

预设和 `recent` 都不能同时传起止时间。时间模式会返回 `window.from`、`window.to` 和 `window.max_points`。记录保留策略会限制可查历史。

时间模式的 `sample_count` 是区间内的执行总数，最近执行模式则为实际读取的次数。`sampled=true` 表示发生了抽样，此时 `samples` 长度小于 `sample_count`。超限时服务端按时间分段选取真实记录，保留首尾两条。若要收集每次执行，请缩短区间直至 `sampled=false`，合并相邻区间时按看板项 ID 和 `record_id` 去重。

## 响应字段

下面是仅含一个样本的分享快照示例，省略了部分布局和样式字段。

```json
{
  "name": "账号运营看板",
  "generated_at": "2026-09-08T02:01:00Z",
  "groups": [
    {
      "monitor": {
        "id": "monitor-account",
        "name": "示例账号",
        "module_type": "social-media-xiaohongshu",
        "enabled": true
      },
      "items": [
        {
          "id": "item-followers",
          "name": "粉丝数",
          "enabled": true,
          "source_label": "账号数据 · 粉丝数",
          "value_type": "number",
          "unit": "人",
          "visualization": { "type": "line" },
          "active_trend_rules": 0,
          "sample_count": 1,
          "sampled": false,
          "current": {
            "record_id": "record-1",
            "started_at": "2026-09-08T02:00:00Z",
            "raw_value": 12300,
            "numeric": 12300,
            "approximate": true,
            "display": "≈ 12300",
            "state": "success",
            "level": "success"
          },
          "samples": [
            {
              "record_id": "record-1",
              "started_at": "2026-09-08T02:00:00Z",
              "raw_value": 12300,
              "numeric": 12300,
              "approximate": true,
              "display": "≈ 12300",
              "state": "success",
              "level": "success"
            }
          ]
        }
      ]
    }
  ]
}
```

- `name` 是分享名称，`generated_at` 是服务端生成快照的时间。判断数据新鲜度请看 `current.started_at`。读取快照不会触发监控执行。
- `groups[].monitor` 仅含监控的 ID、名称、模块类型和启用状态。`groups[].items[]` 是该组可见卡片。公开响应不含监控配置、通知渠道、阈值或趋势规则明细。
- 普通卡片的 `current` 对应 `samples` 最后一条。指定历史区间时，它表示**区间末次执行**，即使该次取值失败也不会回退到上一个有效值。无记录时 `samples` 为 `[]`，响应省略 `current`。
- `value_type` 为 `number`、`boolean` 或 `text`。单位在卡片的可选字段 `unit` 中。`active_trend_rules` 是当前处于触发状态的趋势规则数，查询历史区间不会重算当时的告警状态。

| 样本字段 | 读取建议 |
| --- | --- |
| `record_id`、`started_at` | 执行记录 ID 和开始时间。同一次执行可为多个看板项提供样本 |
| `raw_value` | 提取到的原值。布尔反转影响显示和状态，原值保留。缺失时可能省略，`false` 和 `0` 都是有效值 |
| `numeric`、`approximate` | 有效数值才有 `numeric`。缺失时保留空点。若 `approximate=true`，该数值来自页面缩略计数，即使 `sampled=false` 也仍是约数 |
| `display`、`label` | 格式化文本和可选状态标签。`display` 可能带 `≈` 或显示“未知” |
| `level`、`state` | `level` 区分 `success`、`warning`、`failure`、`unknown`。数值和文本映射的 `warning` 在 `state` 中归为 `failure`，区分警告请读 `level` |
| `color`、`height` | 用于渲染状态条，计算指标请读原值或数值 |

### 叠加卡片

`visualization.type="overlay"` 的卡片没有独立样本，`samples=[]` 且没有 `current`。遍历 `visualization.series[]`，用每个 `id` 在**所有分组**的普通卡片中找到对应的 `items[].id`，读取其 `samples`。`normalized` 仅影响绘图，接口返回原始读数。

公开响应只保留分享范围内的数值来源，若没有可见来源，`series` 可能省略。分享叠加卡片时也要选中所需的来源项或分组。

## 管理看板

管理接口需要管理员会话或 REST API Token。下面的读取示例假定已通过环境变量 `MEERKIT_API_TOKEN` 提供带 `api:read` 的令牌。请勿把管理令牌发给分享页访客。

```bash
BASE='https://monitor.example.com'
curl -fsS -H "Authorization: Bearer $MEERKIT_API_TOKEN" \
  "$BASE/api/v1/status-board?range=24h" | jq '
  .groups[] | .monitor.id as $monitor | .items[]
  | {monitor_id: $monitor, id, name, value_type: .source.value_type, current, samples}'
```

| 目标 | GET 路径 |
| --- | --- |
| 读取所有已添加卡片的当前值和历史 | `/api/v1/status-board`，从 `groups[].items[]` 按卡片 ID 筛选。管理快照的类型字段在 `source.value_type` |
| 查看某张卡片的来源、阈值和配置 | `/api/v1/status-board/items/:id`，不含 `current` 和 `samples` |
| 查询添加卡片时可选的条件和字段 | `/api/v1/status-board/sources?monitor_id=:monitor_id` |
| 追溯某个样本的完整执行记录 | `/api/v1/monitors/:monitor_id/records/:record_id`，分别使用分组的 `monitor.id` 和样本的 `record_id` |

## 管理分享链接

以下路径均以 `/api/v1` 为前缀。读取需要 `api:read`，写入需要 `api:write`。使用管理员 Cookie 写入时还要发送 `X-CSRF-Token`。分享令牌只能读取对应公开快照。

| 方法 | 路径 | 成功响应 |
| --- | --- | --- |
| GET | `/status-board/shares` | 200，直接返回分享数组，包含已停用的链接 |
| POST | `/status-board/shares` | 201，返回新分享对象 |
| PATCH | `/status-board/shares/:id` | 200，返回更新后的对象，原页面和 API 地址保持不变 |
| DELETE | `/status-board/shares/:id` | 204，停用，原链接立即失效 |
| POST | `/status-board/shares/:id/restore` | 204，恢复原链接和 API 地址 |
| DELETE | `/status-board/shares/:id/permanent` | 204，永久删除，须先停用 |

分享对象包含 `id`、`name`、`monitor_ids`、`item_ids`、`active`、`created_at` 和 `url`。管理操作使用**分享记录的 `id`**。读取公开数据使用 **`url` 末尾的令牌**，响应没有单独的 `token` 字段。

已有管理权限但手头没有分享链接时，先列出名称、分享 ID 和启用状态。下例沿用 `BASE` 和管理令牌。

```bash
curl -fsS -H "Authorization: Bearer $MEERKIT_API_TOKEN" \
  "$BASE/api/v1/status-board/shares" | jq -r '.[] | [.name, .id, .active] | @tsv'
```

把第二列的分享 ID 填入 `SHARE_ID`。下面的命令查找有效分享并转换地址，第二次请求只使用公开地址。

```bash
SHARE_ID='share-example'
PUBLIC_PATH=$(curl -fsS -H "Authorization: Bearer $MEERKIT_API_TOKEN" \
  "$BASE/api/v1/status-board/shares" | jq -er --arg id "$SHARE_ID" '
  .[] | select(.id == $id and .active) | .url
  | sub("^/shared/status-board/"; "/api/v1/public/status-board/")') &&
  curl -fsS "$BASE$PUBLIC_PATH" | jq .
```

创建和编辑可使用相同的 JSON 请求体。以下示例只分享两张卡片。

```json
{
  "name": "账号运营看板",
  "monitor_ids": [],
  "item_ids": ["item-followers", "item-likes"]
}
```

- 名称去除首尾空白后为 1–80 个字符。ID 来自管理快照，`monitor_ids` 取分组的 `monitor.id`，`item_ids` 取卡片的 `id`。
- 分享整个分组会自动公开该组后续新增的卡片。只选单项时，新增项需要编辑分享后才会公开。服务端会去重并移除已由分组覆盖的单项，处理后总计须为 1–200 个选择。
- PATCH 需要同时提交 `name`、`monitor_ids`、`item_ids` 并替换原有选择。未选择的类别传 `[]`。如果链接泄露，应停用旧链接并创建新分享。编辑或恢复会沿用原令牌。

## 刷新与排错

公开接口提供 HTTP 快照。内置分享页仅在页面可见时每 15 秒定时刷新，另支持手动刷新。自动化调用可按监控执行频率轮询，一次请求提取多张卡片。公开接口没有专用 WebSocket。管理端可使用 `/api/v1/status-board/ws`。

| 现象 | 排查方法 |
| --- | --- |
| 返回 HTML | 检查是否仍在请求 `/shared/status-board/` 页面地址 |
| 200 且 `groups=[]` | 链接有效，但当前范围没有可展示的卡片。请分享者核对选择 |
| 400 `invalid_timezone` | 请提供一个有效时区，例如 `timezone=Asia/Shanghai`，或省略该参数使用默认格式 |
| 400 `invalid_time_range` | 检查预设、时区编码、起止顺序、90 天限制及 `max_points`。最新值查询请移除时间和抽样参数 |
| 400 `invalid_view` 或 `invalid_item_id` | 检查 `view=latest` 的拼写，`item_id` 需要与它一起使用且只能传一个非空 ID |
| 404 `share_not_found` | 分享令牌错误、链接已停用或已删除。请分享者确认后再重试 |
| 401 `authentication_required` 或 403 `insufficient_scope` | 管理 API 凭据无效或缺少对应权限。仅有分享链接时请使用公开路径 |
| 400 `validation_error` 或 409 `share_active` | 核对分享范围和必填字段，永久删除前先停用 |
| 503 `status_board_unavailable` 或 500 `status_board_failed` | 看板服务不可用或生成快照失败，请稍后重试并检查服务日志 |

排错时可用 `curl -i "$API"` 查看响应状态和 JSON 中的 `code`、`message`。公开快照成功响应带有 `Cache-Control: no-store`、`Referrer-Policy: no-referrer` 和 `X-Robots-Tag: noindex, nofollow`。
