# 部署与升级

Meerkit 分别发布应用本体、监控插件和浏览器扩展。应用包中的宿主可执行文件内嵌管理界面和文档站点，附带示例配置、README 和 Apache-2.0 许可证。运行时配置、数据库和插件安装文件均由原部署目录保存。

## 构建发布包

从源码构建需要 Go 1.26、Node.js 22、npm 和平台打包工具。

```bash
make deps
make package-release \
  VERSION=v0.1.0 \
  TARGETS=linux/amd64,linux/arm64
```

应用包输出位于 `dist/releases`。另行执行 `make package-plugins TARGETS=linux/amd64` 和 `make package-browser` 获取监控插件与浏览器扩展。监控插件签名与发布步骤见[打包与发布](/development/releasing)。

## 公开文档

应用启动后访问 `/docs/` 即可查看随当前二进制发布的文档。管理界面和登录页面右上角均有“使用文档”入口，在新标签页打开。文档及其静态资源无需登录，管理 API 的认证要求保持不变。

文档内嵌于二进制，部署时无需 Node.js、VitePress 服务或独立文档目录。替换二进制后文档随应用更新。反向代理需把 `/docs` 与 `/docs/` 下的请求转发到 Meerkit，不应为该路径额外增加登录拦截。

## 目录规划

建议把只读发布内容和可写运行数据分开：

```text
/opt/meerkit/
  meerkit
  LICENSE
/etc/meerkit/config.yaml
/var/lib/meerkit/
/var/log/meerkit/
```

```yaml
server:
  address: 127.0.0.1
  port: 8080
storage:
  data_dir: /var/lib/meerkit
logging:
  file:
    directory: /var/log/meerkit
```

正式宿主只恢复数据目录内已安装且已启用的插件，不扫描可执行文件同级的 `plugins/`。新部署需要通过插件管理页手动导入、确认发布者信任并启用插件。`plugins.source_dir` 只对版本为 `dev` 的宿主生效。

## 进程管理

Meerkit 在收到 `SIGINT` 或 `SIGTERM` 后停止调度、关闭插件，并给 HTTP 服务最多 10 秒完成优雅退出。可以交给 systemd、runit、s6 或容器编排器管理。

下面只是部署方可采用的 systemd 示例，仓库不会生成或安装该单元：

```ini
[Unit]
Description=Meerkit monitoring service
After=network-online.target

[Service]
User=meerkit
Group=meerkit
WorkingDirectory=/opt/meerkit
ExecStart=/opt/meerkit/meerkit --config /etc/meerkit/config.yaml serve
Restart=on-failure
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
```

插件是宿主的子进程，服务账户必须能执行已安装制品，并能在数据目录创建 Unix Domain Socket、插件日志和安装文件。

## 健康检查

无需认证的端点：

| 端点 | 成功 | 含义 |
| --- | --- | --- |
| `GET /healthz` | `200 {"status":"ok"}` | HTTP 进程正在响应 |
| `GET /readyz` | `200 {"status":"ready"}` | 数据库 Ping 成功 |

`readyz` 不检查每个插件或外部监控目标。插件健康状态应从插件管理页或 API 获取。

## 反向代理

应用当前只启动普通 HTTP Server，不直接配置 TLS。跨主机或公网访问时应：

1. 让 Meerkit 监听回环或受保护的内部地址。
2. 由反向代理终止 HTTPS。
3. 转发普通 HTTP、WebSocket Upgrade 和长连接日志流。
4. 限制源站端口只对代理开放。
5. 为登录端点增加边缘限速和访问日志保护。

浏览器执行节点跨主机连接时，还要确保 `/api/v1/browser/extension/ws` 可通过 `wss://` Upgrade，并允许 Chrome 扩展连接保持长时间空闲。该端点使用首帧配对令牌，不依赖管理页面 Cookie；不要绕过代理直接暴露 Meerkit 源站端口。管理界面的 `/api/v1/browser/debug/ws` 同样需要 WebSocket 转发。

## 单实例约束

当前调度器没有分布式任务租约。同一个数据库同时运行多个 Meerkit 实例会让各实例分别调度同一监控，可能产生重复执行和通知。因此当前部署应保持单个活动宿主；数据库高可用不等于应用可以水平扩容。

## 备份

升级前至少备份以下内容。

- SQLite：停机后的整个 `storage.data_dir`。
- MySQL：数据库的一致性备份。
- 已导入插件包和信任状态：它们分别位于数据目录和数据库，两者应保持同一恢复点。
- 浏览器配对令牌：位于 `${storage.data_dir}/browser/pairing-token`；恢复到新环境后应评估是否立即轮换。
- 外部配置文件。
- 官方插件签名私钥仅在发布系统单独备份，绝不能放入应用备份或发布包。

日志通常不参与业务恢复，可按审计要求另行归档。

## 升级流程

1. 读取新版本说明并备份数据库和数据目录。
2. 停止旧宿主，避免 SQLite 快照和任务重复。
3. 从新应用包取出宿主可执行文件，仅替换旧 `meerkit`，Windows 替换 `meerkit.exe`。
4. 保留原配置、数据目录和日志目录。
5. 启动新宿主；默认 `auto_migrate` 会应用数据库迁移。
6. 检查 `/readyz`、系统日志、插件状态和一个手动监控执行。

不要用同一个插件 ID 和版本发布不同内容，导入器会拒绝这种替换。插件升级应提升包版本，并在配置结构变化时提升 `config_version` 和实现迁移。

## 保持现有相对路径部署

在 `/home/apps/meerkit` 下部署时，可继续使用默认 `./data` 和 `./logs`。务必从原工作目录启动，保持 `storage.data_dir` 和数据库连接指向原位置。不要每次把工作目录切换到一个新的版本目录，已安装插件记录中包含绝对路径，直接搬迁数据目录需要额外核查路径。

应用升级不需要复制恢复数据到新目录。停止旧进程，备份旧二进制、配置、数据目录和外部数据库，替换二进制后从原工作目录启动即可。旧发行包遗留的同级 `plugins/` 不会再被读取，现有已安装插件继续从 `data/plugins` 运行。不要删除 `data/plugins`。

只替换二进制也可能触发数据库自动迁移，因此数据库与数据备份仍然必要。若需回退，请确认数据库兼容性，必要时一起恢复升级前的一致性备份。

## 手动升级监控插件

1. 单独取得目标平台的新版本插件包并备份数据库、数据目录与配置。
2. 在插件管理页导入压缩包，查看发布者指纹和模块信息。
3. 按需确认发布者信任，再启用新版本。同 ID 的旧版本会在成功切换后停用。
4. 检查插件状态，并手动执行相关监控。配置结构变化时，候选插件须提供有效迁移并通过配置校验。
5. 迁移失败时查看插件日志。不要卸载仍在使用的旧版本，也不要通过篡改版本号强制导入。

首次导入与后续升级使用相同流程，宿主升级不会代为升级插件。旧版本包的版本号无需与宿主一致，具体兼容条件见[打包与发布](/development/releasing)。插件降级可能需要恢复配置及数据库备份。

## 手动升级浏览器扩展

独立扩展 ZIP 解压后可作为已解压扩展加载。升级时将新运行资源更新到原扩展目录，然后在 `chrome://extensions` 中重新加载原扩展，检查连接、配对和任务执行。保留原加载路径与浏览器配置，不要先删除原扩展，避免扩展身份或本地设置变化。宿主不会安装、覆盖或升级浏览器中的扩展。
