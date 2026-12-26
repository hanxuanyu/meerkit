# 构建与发布脚本

[English](README.en.md) · [发布文档](../docs/development/releasing.md)

应用本体、监控插件和浏览器扩展独立发布。所有命令从仓库根目录执行。

| 命令 | 输出 | 内容 |
| --- | --- | --- |
| `make package VERSION=v0.1.0 TARGETS=linux/amd64` | `dist/releases/meerkit-linux-amd64.tar.gz` | 内嵌管理界面与公开文档站点的宿主、示例配置和许可证 |
| `make package-plugins TARGETS=linux/amd64` | `dist/plugins` | 每个监控插件的独立平台包，跳过 template |
| `make package-plugin PLUGIN=plugins/network TARGETS=linux/amd64` | `dist/plugins` | 指定监控插件包 |
| `make package-browser` | `dist/browser-extension/meerkit-browser-agent-<版本>.zip` | 浏览器扩展运行资源和许可证 |

Make 的宿主与监控插件打包默认覆盖 macOS、Linux、Windows 的 amd64 和 arm64。可用 `RELEASE_OUTPUT`、`PLUGIN_OUTPUT`、`BROWSER_OUTPUT` 覆盖输出目录。

## 直接调用

```bash
scripts/package.sh dist/releases linux/amd64
scripts/package-plugins.sh dist/plugins linux/amd64
scripts/package-plugins.sh --plugin plugins/network --targets current
go run ./cmd/browserpack --output dist/browser-extension
```

```powershell
./scripts/package.ps1 -Output dist/releases -Targets linux/amd64 -Version v0.1.0
./scripts/package-plugins.ps1 -Output dist/plugins -Targets linux/amd64
go run ./cmd/browserpack --output dist/browser-extension
```

宿主及监控插件脚本直接调用时默认当前平台，多平台用逗号分隔。宿主 Shell 脚本为 Windows 输出 ZIP，其他平台输出 tar.gz。宿主 PowerShell 脚本沿用所有平台输出 ZIP 的行为。

宿主包和包内目录固定命名为 `meerkit-<系统>-<架构>`，同名产物会被覆盖。版本、完整 Git commit 和平台保存在 `BUILD_INFO.txt`。`MEERKIT_VERSION` 或 PowerShell `-Version` 设置宿主版本。所有宿主 Go 构建使用 `CGO_ENABLED=0` 和 `-trimpath`。

浏览器扩展版本独立取自 `browser-extension/manifest.json`，ZIP 根目录包含 manifest，可直接解压加载。测试、开发工具和运行数据不进入扩展包。

## 监控插件签名

`make package-plugins` 和 `make package-plugin` 默认使用 `keys/meerkit-official.private.key` 签名。宿主用内嵌的 `internal/plugin/official.public.key` 识别官方签名。默认密钥缺失或不匹配时打包失败。本地测试可用 `make package-plugins UNSIGNED=1 PLUGIN_OUTPUT=dist/test-plugins`。自定义发布者可使用以下命令。

```bash
make generate-key KEY_PREFIX=./keys/meerkit-release
make package-plugins TARGETS=linux/amd64 \
  SIGN_KEY=./keys/meerkit-release.private.key KEY_ID=meerkit-release-2026
```

直接调用批量脚本时，设置 `MEERKIT_PLUGIN_SIGN_KEY` 和 `MEERKIT_PLUGIN_KEY_ID` 以启用签名。单插件脚本使用 `--sign-key` 和 `--key-id`，PowerShell 使用 `-SignKey` 和 `-KeyID`。私钥仅保存在发布环境，单独备份，禁止提交或打入发行包。

## 部署与升级

正式宿主不会自动导入旁边的 `plugins/`。监控插件通过管理页独立导入、信任和启用。应用升级先停机并备份数据库、数据及配置，然后仅替换宿主二进制，保持原工作目录和数据路径。数据库自动迁移仍可能影响回退。

`meerkit-plugincheck` 不再进入宿主包，需要时单独构建。

```bash
go build -o meerkit-plugincheck ./cmd/plugincheck
```

第三方语言插件自行构建制品，遵循插件包格式与协议。兼容边界和升级说明见[发布文档](../docs/development/releasing.md)与[部署文档](../docs/operations/deployment.md)。

应用构建会同时构建 `web` 与 `docs`，需先执行 `make deps` 安装依赖。文档内嵌在二进制中，通过 `/docs/` 公开访问，登录页与应用右上角均有入口，无需独立部署文档目录。
