SHELL := /bin/sh
.DEFAULT_GOAL := help

GO ?= go
NPM ?= npm
CURL ?= curl
AIR_VERSION ?= v1.67.4
AIR_BIN ?= $(CURDIR)/.tools/bin/air

WEB_DIR ?= web
DOCS_DIR ?= docs
PLUGIN_OUTPUT ?= dist/plugins
RELEASE_OUTPUT ?= dist/releases
BROWSER_OUTPUT ?= dist/browser-extension
TARGETS ?= darwin/amd64,darwin/arm64,linux/amd64,linux/arm64,windows/amd64,windows/arm64
PLUGIN ?=
KEY_PREFIX ?= keys/meerkit-official
SIGN_KEY ?= $(MEERKIT_PLUGIN_SIGN_KEY)
KEY_ID ?= $(MEERKIT_PLUGIN_KEY_ID)
UNSIGNED ?= 0
VERSION ?= $(MEERKIT_VERSION)
BACKEND_ARGS ?=
DOCS_PORT ?= 5174
DOCS_ARGS ?= --base /docs/
FRONTEND_ARGS ?=
DEV_BACKEND_READY_URL ?= http://127.0.0.1:8080/readyz
DEV_BACKEND_WAIT_SECONDS ?= 60
DEV_DOCS_WAIT_SECONDS ?= 60
DEV_DOCS_READY_URL ?= http://127.0.0.1:$(DOCS_PORT)/docs/

.PHONY: help deps dev dev-backend dev-frontend dev-tools frontend-build prepare-frontend-assets \
	docs-dev docs-build docs-preview \
	package package-plugins package-plugin package-browser package-release plugins release generate-key keygen clean reset

help:
	@printf '%s\n' \
		'Meerkit development and release commands:' \
		'' \
		'  make deps               Install frontend and Go dependencies' \
		'  make dev                Start the backend, frontend, and live documentation' \
		'  make dev-backend        Start only the Go backend' \
		'  make dev-tools          Install the pinned backend hot-reload tool' \
		'  make dev-frontend       Start only the Vite frontend' \
		'  make frontend-build     Build the UI and embedded public documentation' \
		'  make docs-dev           Start the VitePress documentation site' \
		'  make docs-build         Build the documentation site' \
		'  make docs-preview       Preview the built documentation site' \
		'  make package-plugins    Sign and package all publishable plugins' \
		'  make package-plugin     Package PLUGIN=<plugin directory>' \
		'  make package-browser    Package the browser extension separately' \
		'  make package            Build host archives for all six targets' \
		'  make package-release    Build host archives' \
		'  make generate-key       Generate an Ed25519 signing key pair' \
		'  make clean              Remove generated build artifacts' \
		'  make reset              Remove build artifacts and local runtime state' \
		'' \
		'Common overrides:' \
		'  Default targets: darwin, linux, windows on amd64 and arm64' \
		'  TARGETS=linux/amd64,linux/arm64  SIGN_KEY=path  KEY_ID=name' \
		'  Plugin signing defaults to keys/meerkit-official.private.key (UNSIGNED=1 for local tests)' \
		'  VERSION=v0.1.0  KEY_PREFIX=keys/meerkit-official' \
		'  BACKEND_ARGS="--config config.yaml"  FRONTEND_ARGS="--host 0.0.0.0"' \
		'  DEV_BACKEND_READY_URL=http://127.0.0.1:8080/readyz  DEV_BACKEND_WAIT_SECONDS=60' \
		'  DOCS_PORT=5174  DOCS_ARGS="--base /docs/"  DEV_DOCS_WAIT_SECONDS=60' \
		'  AIR_VERSION=v1.67.4  AIR_BIN=/path/to/air'

deps: dev-tools
	$(GO) mod download
	$(NPM) --prefix $(WEB_DIR) ci
	$(NPM) --prefix $(DOCS_DIR) ci

dev-tools:
	@if [ ! -x "$(AIR_BIN)" ]; then \
		mkdir -p "$(dir $(AIR_BIN))"; \
		echo "Installing Air $(AIR_VERSION) into $(AIR_BIN)..."; \
		GOBIN="$(abspath $(dir $(AIR_BIN)))" $(GO) install github.com/air-verse/air@$(AIR_VERSION); \
	fi

prepare-frontend-assets:
	@if [ ! -f "$(WEB_DIR)/dist/index.html" ] || [ ! -f "$(WEB_DIR)/dist/docs/index.html" ]; then \
		echo "UI or documentation assets are missing; building them for the Go embed..."; \
		$(NPM) --prefix "$(WEB_DIR)" run build; \
	fi

# Keep development processes and their prerequisites independent of shell proxies.
# Target-specific exports also reach the recursive make calls and Air restarts.
dev dev-backend dev-frontend docs-dev: export HTTP_PROXY :=
dev dev-backend dev-frontend docs-dev: export HTTPS_PROXY :=
dev dev-backend dev-frontend docs-dev: export ALL_PROXY :=
dev dev-backend dev-frontend docs-dev: export http_proxy :=
dev dev-backend dev-frontend docs-dev: export https_proxy :=
dev dev-backend dev-frontend docs-dev: export all_proxy :=
dev dev-backend dev-frontend docs-dev: export NO_PROXY := *
dev dev-backend dev-frontend docs-dev: export no_proxy := *
dev dev-backend dev-frontend docs-dev: export npm_config_proxy :=
dev dev-backend dev-frontend docs-dev: export npm_config_https_proxy :=
dev dev-backend dev-frontend docs-dev: export NODE_USE_ENV_PROXY := 0

dev: export MEERKIT_DOCS_DEV_URL = http://127.0.0.1:$(DOCS_PORT)

dev: prepare-frontend-assets
	@set -eu; \
	backend_pid=''; \
	frontend_pid=''; \
	docs_pid=''; \
	cleanup() { \
		trap - EXIT HUP INT TERM; \
		for pid in "$$backend_pid" "$$frontend_pid" "$$docs_pid"; do \
			[ -z "$$pid" ] || kill "$$pid" 2>/dev/null || true; \
		done; \
		for pid in "$$backend_pid" "$$frontend_pid" "$$docs_pid"; do \
			[ -z "$$pid" ] || wait "$$pid" 2>/dev/null || true; \
		done; \
	}; \
	trap cleanup EXIT; \
	trap 'exit 130' HUP INT TERM; \
	if ! command -v "$(CURL)" >/dev/null 2>&1; then \
		echo "Readiness probe command not found: $(CURL)" >&2; \
		exit 127; \
	fi; \
	$(MAKE) --no-print-directory dev-backend & backend_pid=$$!; \
	echo "Waiting for backend readiness at $(DEV_BACKEND_READY_URL)..."; \
	elapsed=0; \
	until $(CURL) --noproxy '*' --fail --silent --max-time 1 "$(DEV_BACKEND_READY_URL)" >/dev/null 2>&1; do \
		if ! kill -0 "$$backend_pid" 2>/dev/null; then \
			status=0; \
			wait "$$backend_pid" || status=$$?; \
			[ "$$status" -ne 0 ] || status=1; \
			echo "Backend exited before becoming ready." >&2; \
			exit "$$status"; \
		fi; \
		if [ "$$elapsed" -ge "$(DEV_BACKEND_WAIT_SECONDS)" ]; then \
			echo "Backend did not become ready within $(DEV_BACKEND_WAIT_SECONDS) seconds." >&2; \
			exit 1; \
		fi; \
		sleep 1; \
		elapsed=$$((elapsed + 1)); \
	done; \
	echo 'Backend is ready; starting live documentation...'; \
	$(MAKE) --no-print-directory docs-dev & docs_pid=$$!; \
	elapsed=0; \
	until $(CURL) --noproxy '*' --fail --silent --max-time 1 "$(DEV_DOCS_READY_URL)" >/dev/null 2>&1; do \
		if ! kill -0 "$$docs_pid" 2>/dev/null || ! kill -0 "$$backend_pid" 2>/dev/null; then \
			echo 'A development service exited before documentation became ready.' >&2; \
			exit 1; \
		fi; \
		if [ "$$elapsed" -ge "$(DEV_DOCS_WAIT_SECONDS)" ]; then \
			echo "Documentation did not become ready within $(DEV_DOCS_WAIT_SECONDS) seconds." >&2; \
			exit 1; \
		fi; \
		sleep 1; \
		elapsed=$$((elapsed + 1)); \
	done; \
	echo 'Documentation is ready; starting Vite frontend with live /docs/ proxy...'; \
	$(MAKE) --no-print-directory dev-frontend & frontend_pid=$$!; \
	while kill -0 "$$backend_pid" 2>/dev/null && kill -0 "$$frontend_pid" 2>/dev/null && kill -0 "$$docs_pid" 2>/dev/null; do \
		sleep 1; \
	done; \
	status=0; \
	if ! kill -0 "$$backend_pid" 2>/dev/null; then \
		wait "$$backend_pid" || status=$$?; \
	elif ! kill -0 "$$docs_pid" 2>/dev/null; then \
		wait "$$docs_pid" || status=$$?; \
	else \
		wait "$$frontend_pid" || status=$$?; \
	fi; \
	exit "$$status"

dev-backend: prepare-frontend-assets dev-tools
	$(AIR_BIN) -c .air.toml -- $(BACKEND_ARGS)

dev-frontend:
	$(NPM) --prefix $(WEB_DIR) run dev -- $(FRONTEND_ARGS)

frontend-build:
	$(NPM) --prefix $(WEB_DIR) run build

docs-dev:
	$(NPM) --prefix $(DOCS_DIR) run dev -- --port $(DOCS_PORT) --strictPort $(DOCS_ARGS)

docs-build:
	$(NPM) --prefix $(DOCS_DIR) run build

docs-preview:
	$(NPM) --prefix $(DOCS_DIR) run preview

# A missing release key must not silently produce unsigned release archives.
package-plugins package-plugin:
	@set -eu; \
	if [ "$@" = package-plugin ] && [ -z "$(PLUGIN)" ]; then \
		echo 'PLUGIN is required, for example: make package-plugin PLUGIN=plugins/network' >&2; \
		exit 2; \
	fi; \
	sign_key="$(SIGN_KEY)"; key_id="$(KEY_ID)"; \
	case "$(UNSIGNED)" in \
		1) if [ -n "$$sign_key$$key_id" ]; then echo 'UNSIGNED=1 conflicts with signing options' >&2; exit 2; fi ;; \
		0) if [ -z "$$sign_key$$key_id" ]; then \
			sign_key="$(KEY_PREFIX).private.key"; key_id=meerkit-official; \
		elif [ -z "$$sign_key" ] || [ -z "$$key_id" ]; then \
			echo 'SIGN_KEY and KEY_ID must be set together' >&2; exit 2; \
		fi ;; \
		*) echo 'UNSIGNED must be 0 or 1' >&2; exit 2 ;; \
	esac; \
	if [ "$@" = package-plugins ]; then \
		MEERKIT_PLUGIN_SIGN_KEY="$$sign_key" MEERKIT_PLUGIN_KEY_ID="$$key_id" ./scripts/package-plugins.sh "$(PLUGIN_OUTPUT)" "$(TARGETS)"; \
	else \
		set -- --plugin "$(PLUGIN)" --output "$(PLUGIN_OUTPUT)" --targets "$(TARGETS)"; \
		if [ -n "$$sign_key" ]; then set -- "$$@" --sign-key "$$sign_key" --key-id "$$key_id"; fi; \
		./scripts/package-plugins.sh "$$@"; \
	fi

package-browser:
	$(GO) run ./cmd/browserpack --output "$(BROWSER_OUTPUT)"

package-release:
	@MEERKIT_VERSION="$(VERSION)" \
		./scripts/package.sh "$(RELEASE_OUTPUT)" "$(TARGETS)"

generate-key:
	./scripts/package-plugins.sh --generate-key "$(KEY_PREFIX)"

clean:
	rm -rf ./dist ./web/dist ./docs/.vitepress/.temp ./docs/.vitepress/cache ./docs/.vitepress/dist ./.air ./.gocache
	rm -f ./meerkit ./meerkit.exe

reset: clean
	rm -rf ./data ./logs
	rm -f ./config.yaml ./*.db ./*.db-shm ./*.db-wal
	@printf '%s\n' 'Project reset complete; keys/ and installed dependencies were preserved.'

plugins: package-plugins
package: package-release
release: package-release
keygen: generate-key
