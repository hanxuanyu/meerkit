# 日志与排障

Meerkit 把宿主业务日志、HTTP 访问日志和每个插件版本的进程日志分开保存。管理界面的“系统日志”页可以查看并实时跟随这些来源。

## 默认路径

| 日志 | 默认路径 |
| --- | --- |
| 主应用 | `./logs/meerkit.log` |
| HTTP 访问 | `./logs/meerkit-access.log` |
| 插件进程 | `./data/plugins/logs/<id>-<version>.log` |

主日志默认同时输出到控制台和轮转文件；访问日志默认只写文件。文件达到 100 MiB 后轮转，最多保留 7 个旧文件、30 天，并压缩旧文件。

运行时可以切换 `debug`、`info`、`warn`、`error` 级别，以及 `text`、`simple`、`json` 格式。至少要启用控制台或业务文件之一。

## 启动失败

先直接运行并观察 stderr：

```bash
./meerkit --config /etc/meerkit/config.yaml serve
```

常见原因：

- 配置文件路径错误或 YAML 无法解析。
- 端口已占用，或监听地址无效。
- 数据目录、日志目录不可写。
- MySQL DSN 无法连接、缺少数据库或权限不足。
- `auto_migrate: false` 但数据库 Schema 尚未安装。
- `plugins.trusted_keys` 不是合法 Base64 Ed25519 公钥。

使用 `GET /readyz` 区分 HTTP 进程存活与数据库可用性。

## MySQL 采集时报看板未更新

旧版本可能在采集时出现 `status board item <id> was not updated`。MySQL 默认返回实际发生变化的行数，看板运行状态与上次一致时更新返回 0。旧代码把它当作记录不存在，并回滚整个执行事务，因此采集结果也可能没有保存。局域网部署本身不会改变这一数据库行为。

当前版本在返回 0 时会在同一事务中检查记录是否仍存在。相同状态正常提交，记录被并发删除时仍报错并回滚。修复不要求修改 MySQL DSN。旧版本可临时在 DSN 中设置 `clientFoundRows=true`，使驱动返回匹配行数。

## 创建 API 令牌提示缺表

`SQL logic error: no such table: api_tokens (1)` 来自 SQLite。若预期使用 MySQL，先核对启动日志中的 `database_type`、实际加载的配置文件和环境变量，以及请求访问的服务实例。

早期令牌功能只更新了 v1 的建表逻辑，已经记录 v1 的数据库不会重新建表。当前初始化流程在 v1 中统一创建 `api_tokens` 及索引，SQLite 与 MySQL 共用此流程，没有新增独立迁移。重新初始化数据库时应确保 `storage.database.auto_migrate: true`，并允许服务账户执行建表与索引操作。启动时还会检查实际令牌表，避免服务运行后才在创建令牌时发现缺表。

配置和业务备份导入不会删除令牌表，也不会把来源实例的 API 令牌导入目标实例。全新数据库会在启动时创建令牌表，导入后可创建本实例的令牌。已存在迁移记录但缺少令牌表的旧数据库不会自动补表，若选择重新初始化，应先保留所需备份和主密钥，再清理实际数据库并重新导入业务备份。只删除程序目录不会清理外部 MySQL 数据库。

## 插件无法启用

在插件详情中检查 `trust_state`、`status` 和 `error`，再查看插件日志。

| 错误阶段 | 检查项 |
| --- | --- |
| 导入 | 包格式、清单、当前平台制品、大小和 SHA-256 |
| 信任 | 签名公钥指纹是否已确认；未签名包是否明确确认风险 |
| 启动 | 制品可执行权限；解释器命令是否在服务账户 `PATH` 中 |
| 握手 | stdout 第一行是否为 go-plugin 握手，业务日志是否误写 stdout |
| 健康 | 标准 gRPC Health 的 `plugin` 服务是否为 `SERVING` |
| 模块 | `ListModules` 是否与清单类型和版本一致 |
| 迁移 | `MigrateConfig` 是否能处理已保存的配置版本 |

第三方制品先离线运行：

```bash
./meerkit-plugincheck \
  --manifest ./meerkit-plugin.yaml \
  --artifact ./plugin \
  --suite ./conformance.json
```

## 监控不执行

1. 确认监控已启用。
2. 确认其模块与指定模块版本当前可用。
3. 在编辑器中预览 Cron 和系统时区。
4. 检查主日志是否出现 `schedule is invalid`、`module is unavailable` 或 `concurrency limit reached`。
5. 手动执行一次，区分调度问题和插件执行问题。

达到全局并发上限时，到期任务不会进入等待队列，而是记录警告并跳过该次。需要根据监控耗时和频率调整 `scheduler.max_concurrency`。

## 条件没有触发

- `changed` 第一次执行只建立基线。
- 条件字段应来自插件描述器；JSON 路径或类型错误会得到 `unknown`。
- 上一次比较只使用最近一次成功执行结果。
- `ALL` 中的未知值会让整体为 `unknown`，除非另有规则已经为 `false`。
- 修改监控会清空运行时状态，下一次执行重新建立活动状态。

打开执行详情查看每条规则的 `actual`、`expected`、`state` 和 `message`。

## 通知未送达

先查看执行记录中的投递状态：

- `skipped`：渠道已禁用。
- `error`：打开消息查看目标响应、网络、认证或模板错误。
- `pending` 长时间不变：检查宿主是否在记录提交后退出，或数据库更新是否失败。

Webhook 只有 2xx 成功。SMTP 端口 465 使用隐式 TLS；其他端口使用标准 SMTP 流程。模板中的未知占位符会让发送失败。

## 日志流断开

系统与插件日志流使用 HTTP 流式响应，站内通知和状态看板使用 WebSocket。通过反向代理时要允许 Upgrade、关闭不合适的响应缓冲，并设置足够长的空闲超时。页面会在流断开后重连或重新拉取快照，但代理配置仍决定实时体验。

### Vite 开发代理的连接关闭错误

开发时出现 `ws proxy error` 和 `This socket has been ended by the other party`，表示 WebSocket 代理向已经结束的 TCP 连接继续写入。后端热重载、页面切换或浏览器断开时，尚未转发的心跳与关闭帧可能触发这一时序。

`web/devProxy.js` 在任一端收到 FIN 后立即解除双向转发并结束另一端，连接关闭时释放对应 socket。该处理通过 `web/vite.config.js` 应用于 `/api` 的 WebSocket 代理，保留正常关闭前已经排队的输出，也保留连接拒绝等真实错误日志。

可在 `web` 目录执行 `npm test` 验证代理回归测试。若仍有错误，检查日志中的错误码、后端重启记录以及浏览器是否成功重连。

## 浏览器执行节点

节点未出现在左侧“系统 > 浏览器”页面时：

1. 在扩展弹窗或设置页确认状态，不要只看 Chrome 是否加载扩展。
2. 确认 WebSocket 地址可从运行 Chrome 的主机访问；HTTPS 页面对应使用 `wss://`。
3. 从 Meerkit 重新复制当前配对令牌。令牌轮换后旧扩展不会自动取得新值。
4. 通过反向代理时确认 `/api/v1/browser/extension/ws` 支持 Upgrade 且空闲超时大于心跳周期。
5. 检查 Chrome 的扩展 Service Worker 控制台，以及宿主业务日志中的配对或断线信息。

Action 报错时：

- `browser agent ... is not connected`：Agent 已断开或选择了旧节点。
- `requires tab_id`：该 Action 必须绑定标签页。
- `Selected tab does not belong to the selected window`：目标列表已变化，刷新后重新选择。
- `browser agent concurrency limit reached`：扩展设置的最大并发已满。
- `Browser result exceeds 60 MiB`：完整页面截图过大，改用 WebP/JPEG 并降低图片质量。
- `response chunks exceeded limits or arrived out of order`：大响应超过宿主 64 MiB 重组上限或传输顺序异常；重试并检查反向代理 WebSocket 稳定性。
- Selector 找不到或等待超时：先用 `dom.document`/`dom.query` 验证页面、frame 和选择器；当前原子能力只操作目标标签页主文档。

网络捕获报错时：

- Chrome 同一标签页可能已被 DevTools 或另一 CDP 客户端占用，关闭冲突连接后重试。
- 标签页关闭、扩展断线或插件退出会自动停止捕获，这是预期清理行为。
- `event queue is full` 表示插件未持续消费 `BrowserCapture.Events()`；插件应启动读取协程并在结束后检查 `BrowserCapture.Err()`。
- 响应正文为空可能是 CDP 无法读取、资源类型/URL 规则不匹配，或正文超过配置上限；查看事件的 `error` 与截断字段。

开发排查和生命周期细节见[浏览器自动化架构](/development/browser-automation)。
