# 打包与发布

仓库脚本构建 Meerkit 宿主和官方 Go 插件。第三方语言插件只复用包格式与测试工具，自行负责源码到制品的构建。

## 官方插件

`make package-plugins` 和 `make package-plugin` 默认读取 `keys/meerkit-official.private.key`，以 Ed25519 签名并写入 `meerkit-plugin.sig`。缺少私钥、私钥损坏或默认签名密钥与 `internal/plugin/official.public.key` 不匹配时，打包失败。

```bash
make package-plugins
make package-plugins TARGETS=linux/amd64
make package-plugin PLUGIN=plugins/network TARGETS=linux/amd64
```

脚本扫描 `plugins/*/meerkit-plugin.yaml` 并跳过 `template`。每个目标独立构建，Windows 输出 `.zip`，其他平台输出 `.tar.gz`。发布前检查打包日志中的 `official=true` 和公钥指纹。

### 首次配置和密钥保管

现有发布环境应恢复原私钥。仅在首次建立独立发行身份或有计划地更换密钥时生成新密钥，并将公钥同步到源码后重新构建宿主。

```bash
make generate-key
cp keys/meerkit-official.public.key internal/plugin/official.public.key
```

生成命令拒绝覆盖已有密钥。私钥文件权限为 `0600`，请单独加密备份。仅提交公钥，私钥不得进入 Git、发行包或部署主机。丢失私钥后无法继续以原身份签名。更换公钥需要更新宿主，旧宿主无法自动认定新签名为官方。

### 本地测试和自定义发布者

```bash
make package-plugins UNSIGNED=1 TARGETS=current PLUGIN_OUTPUT=dist/test-plugins
make generate-key KEY_PREFIX=keys/custom
make package-plugins SIGN_KEY=keys/custom.private.key KEY_ID=custom PLUGIN_OUTPUT=dist/custom-plugins
```

自定义发布者须同时指定 `SIGN_KEY` 和 `KEY_ID`，也可使用环境变量 `MEERKIT_PLUGIN_SIGN_KEY` 和 `MEERKIT_PLUGIN_KEY_ID`。这些参数与 `UNSIGNED=1` 互斥。官方身份取决于签名公钥，填写相同的 key ID 不能获得官方身份。

底层 `cmd/pluginpack` 只执行 `go build`，所以不适合第三方语言。它会保留源码清单的 `runtime` 启动配置，把空 `artifacts` 替换为制品路径、大小和 SHA-256，再选择性生成签名信封。

## 应用本体发布

```bash
make package VERSION=v0.1.0 TARGETS=linux/amd64
```

流程构建管理界面和 VitePress 文档，并将二者一起嵌入宿主，再加入 README、示例配置、许可证和 `BUILD_INFO.txt`。宿主包不包含监控插件、浏览器扩展、运行数据或 `meerkit-plugincheck`。检查工具可单独构建。

```bash
go build -o meerkit-plugincheck ./cmd/plugincheck
```

`make package`、`make package-release` 和 `make release` 默认构建 macOS、Linux、Windows 的 amd64 和 arm64 共六个目标，输出到 `dist/releases`。使用 `TARGETS` 和 `RELEASE_OUTPUT` 覆盖目标及目录。Shell 脚本为 Windows 输出 ZIP，其他系统输出 tar.gz。PowerShell 脚本沿用所有目标输出 ZIP 的行为。直接调用脚本默认使用当前平台。

宿主压缩包及包内目录固定命名为 `meerkit-<系统>-<架构>`，例如 `meerkit-linux-amd64.tar.gz`。重复构建会覆盖同名压缩包。版本、完整 Git commit 和平台写入 `BUILD_INFO.txt`，无法取得 commit 时使用 `unknown`。

文档位于公开路径 `/docs/`，管理界面右上角和登录页右上角均提供入口。文档 HTML、搜索索引、图片及脚本都包含在二进制中，部署时无需保留源码文档目录。构建环境须安装 `web` 和 `docs` 的 npm 依赖，`make deps` 会同时安装。

应用升级只需停机后替换其中的 `meerkit` 或 `meerkit.exe`，保留原工作目录、配置和数据。升级前仍须备份数据库及数据目录，数据库自动迁移可能影响降级。

## 浏览器扩展发布

```bash
make package-browser
# PowerShell 或其他环境也可直接运行
go run ./cmd/browserpack --output dist/browser-extension
```

输出 `meerkit-browser-agent-<扩展版本>.zip`，版本取自 `browser-extension/manifest.json`，与宿主版本独立。ZIP 根目录直接包含 Chrome manifest 和运行资源，并携带许可证，排除测试及开发工具。同版本重新打包会覆盖原 ZIP，发布变更时应提升扩展版本。

浏览器中手动解压、加载或重新加载扩展，宿主升级不会更新扩展。

## 插件发布与信任

监控插件仍通过上面的 `make package-plugins` 或 `make package-plugin` 独立发布到 `dist/plugins`，每个插件、版本及目标各自生成压缩包。应用本体打包无需插件签名参数。

正式宿主不再扫描可执行文件旁的 `plugins/`，也不会自动导入或启用随旧发行包遗留的插件。新环境首次启动没有已安装监控模块，需要手动导入并启用插件。开发版的源码插件构建机制保持不变。

通过插件管理页或 `data/plugins/inbox` 导入新版本。宿主验签通过且公钥与内嵌官方公钥一致时，页面显示“官方可信”。未知发布者需要核对并信任公钥指纹，也可预配置 `plugins.trusted_keys`。未签名包须单独确认风险。旧宿主已导入的同一签名包，可在更新宿主后重新导入以刷新官方身份。

导入不会自动切换运行版本。手动启用新版并确认监控正常后，可按版本卸载旧包。首次给已发布的未签名插件增加签名时，须提升插件版本号。同一插件 ID 和版本不能导入不同内容。

## 旧版本兼容与升级检查

- 监控插件和宿主版本号独立。当前宿主 RPC 协议为 `1`，清单 `protocol.min/max` 必须包含该版本。导入与再次启用时均检查清单兼容性。
- 较早的协议 1 插件可以缺少可选 BrowserBridge 服务，普通监控功能继续工作。其他桥接错误仍会阻止启用。
- 平台、运行时、清单 Schema 和模块描述必须符合当前契约。兼容不代表所有历史插件都经过实测。
- 配置版本变化时由候选插件提供 `MigrateConfig`，迁移输出必须为有效 JSON，并通过其 `ValidateConfig`。迁移和校验失败会回滚该批监控配置事务，并恢复原运行插件的执行。
- 完整启用流程涉及数据库、模块注册与进程切换，没有跨资源事务。发生后续数据库或磁盘错误时应检查实际状态，必要时从备份恢复。
- 插件降级需要兼容当前配置和历史结果。没有反向迁移保证，保留旧包不能代替备份。
- 浏览器扩展当前使用 WebSocket 协议 `1`，服务端按扩展声明的能力选择节点。旧扩展缺少的新能力需要单独升级扩展才能使用。

## 第三方语言包

第三方维护者自行：

1. 为每个目标生成单文件制品。
2. 写入最终 `artifacts`，包括运行方式、大小和 SHA-256。
3. 在包根加入清单、README 和许可证。
4. 按 `meerkit-plugin-signature-v1` 规则可选生成 Ed25519 签名。
5. 使用 `meerkit-plugincheck` 对每个可运行目标做黑盒测试。
6. 输出 `.zip` 或 `.tar.gz`。

当前仓库没有提供跨语言通用组包 CLI；包格式和签名负载以清单 Schema、协议文档和 `internal/plugin/signature.go` 为准。

## 发布检查表

- 所有 Go module 测试通过。
- 前端和文档站点构建通过。
- HTTP/TCP 插件黑盒检查通过。
- 版本号没有复用旧内容。
- 发布包包含 Apache-2.0 `LICENSE`。
- 私钥不在 Git、日志或构建产物中。
- 对外公布发布文件 SHA-256 与签名公钥指纹。
- 在全新数据目录执行首次启动和一个监控闭环。
