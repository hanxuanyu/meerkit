# Build and release scripts

[中文](README.md) · [Release documentation](../docs/development/releasing.md)

The host, monitor plugins, and browser extension are published separately. Run commands from the repository root.

| Command | Output | Contents |
| --- | --- | --- |
| `make package VERSION=v0.1.0 TARGETS=linux/amd64` | `dist/releases/meerkit-linux-amd64.tar.gz` | Host with embedded UI and public documentation site, example configuration, and license |
| `make package-plugins TARGETS=linux/amd64` | `dist/plugins` | Separate monitor plugin archives, skipping template |
| `make package-plugin PLUGIN=plugins/network TARGETS=linux/amd64` | `dist/plugins` | One monitor plugin |
| `make package-browser` | `dist/browser-extension/meerkit-browser-agent-<version>.zip` | Browser extension runtime assets and license |

Make defaults to amd64 and arm64 for macOS, Linux, and Windows for host and monitor packages. Override `TARGETS`, `RELEASE_OUTPUT`, `PLUGIN_OUTPUT`, and `BROWSER_OUTPUT` as needed.

## Direct invocation

```bash
scripts/package.sh dist/releases linux/amd64
scripts/package-plugins.sh dist/plugins linux/amd64
go run ./cmd/browserpack --output dist/browser-extension
```

```powershell
./scripts/package.ps1 -Output dist/releases -Targets linux/amd64 -Version v0.1.0
./scripts/package-plugins.ps1 -Output dist/plugins -Targets linux/amd64
go run ./cmd/browserpack --output dist/browser-extension
```

Host and monitor scripts default to the current platform. Multiple targets are comma-separated. The host Shell script creates ZIP archives for Windows and tar.gz archives for other systems. The host PowerShell script retains ZIP output for every target.

Host archives and their top-level directories use stable `meerkit-<os>-<arch>` names. Rebuilding replaces the same archive. `BUILD_INFO.txt` records the version, full Git commit, and target. Set the host version through `MEERKIT_VERSION` or PowerShell `-Version`. Host builds use `CGO_ENABLED=0` and `-trimpath`.

The browser ZIP uses the independent version from `browser-extension/manifest.json`. Its root contains the manifest and runtime assets. Tests and development tools are excluded.

## Monitor plugin signing

`make package-plugins` and `make package-plugin` use `keys/meerkit-official.private.key` by default. The host embeds `internal/plugin/official.public.key` to identify official signatures. A missing or mismatched default key fails the build. For local testing use `make package-plugins UNSIGNED=1 PLUGIN_OUTPUT=dist/test-plugins`. For a custom publisher, run the following commands.

```bash
make generate-key KEY_PREFIX=./keys/meerkit-release
make package-plugins TARGETS=linux/amd64 \
  SIGN_KEY=./keys/meerkit-release.private.key KEY_ID=meerkit-release-2026
```

Direct batch scripts require both `MEERKIT_PLUGIN_SIGN_KEY` and `MEERKIT_PLUGIN_KEY_ID` to sign. For one plugin, pass `--sign-key` and `--key-id` or use `-SignKey` and `-KeyID` in PowerShell. Back up the private key securely and keep it out of Git and release artifacts.

## Deployment and upgrades

Release hosts do not import sibling `plugins/` archives automatically. Import, trust, and enable monitor plugins through the management page. Before replacing the host binary, stop the application and back up its database, data, and configuration. Keep the original working directory and data paths. Database migrations can affect rollback.

The host archive no longer includes `meerkit-plugincheck`. Build it separately when needed.

```bash
go build -o meerkit-plugincheck ./cmd/plugincheck
```

Third-party language plugins build their own artifacts against the documented package and protocol contracts. See the [release documentation](../docs/development/releasing.md) for compatibility requirements.

Host builds compile both `web` and `docs`. Run `make deps` first to install their dependencies. The documentation is embedded in the binary and publicly available at `/docs/`, with links on the login page and application topbar. Deployment requires no separate documentation directory.
