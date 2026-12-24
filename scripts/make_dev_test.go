package scripts

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMakeDevelopmentBypassesProxies(t *testing.T) {
	makefile, err := os.ReadFile("../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	cleared := []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy", "npm_config_proxy", "npm_config_https_proxy"}
	for _, tc := range []struct {
		target string
		direct bool
		tools  []string
	}{
		{"dev", true, []string{"npm-build", "air", "curl", "npm-docs", "npm-dev"}},
		{"dev-backend", true, []string{"npm-build", "air"}},
		{"dev-frontend", true, []string{"npm-dev"}},
		{"docs-dev", true, []string{"npm-docs"}},
		{"frontend-build", false, []string{"npm-build"}},
		{"deps", false, []string{"go", "npm-ci"}},
	} {
		t.Run(tc.target, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, content string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0755); err != nil {
					t.Fatal(err)
				}
			}
			write("Makefile", string(makefile))
			const stub = `#!/bin/sh
set -eu
tool=${0##*/}
case "$tool" in
  npm)
    case "$*" in
      *"run build"*) tool=npm-build ;;
      *"docs run dev"*) tool=npm-docs ;;
      *"run dev"*) tool=npm-dev ;;
      *" ci") tool=npm-ci ;;
      *) exit 2 ;;
    esac
    ;;
  curl)
    printf '%s\n' "$@" >> curl-args
    if [ "$TEST_DEV_TARGET" = dev ]; then
      case "$*" in
        *5174/docs/*) test -f npm-docs-env || exit 1 ;;
        *) test -f air-env || exit 1 ;;
      esac
    fi
    ;;
esac
env > "$tool-env"
case "$tool" in
  air)
    if [ "$TEST_DEV_TARGET" = dev ]; then
      # Keep the backend alive until the frontend has recorded its environment.
      attempt=0
      while [ ! -f npm-dev-env ] && [ "$attempt" -lt 100 ]; do
        sleep 0.05
        attempt=$((attempt + 1))
      done
      test -f npm-dev-env
    fi
    ;;
  npm-docs)
    printf '%s\n' "$@" > docs-args
    if [ "$TEST_DEV_TARGET" = dev ]; then
      attempt=0
      while [ ! -f npm-dev-env ] && [ "$attempt" -lt 100 ]; do
        sleep 0.05
        attempt=$((attempt + 1))
      done
    fi
    ;;
  npm-dev)
    if [ "$TEST_DEV_TARGET" = dev ]; then
      test -f curl-args
      test -f npm-docs-env
      test "$MEERKIT_DOCS_DEV_URL" = http://127.0.0.1:5174
      grep -q http://127.0.0.1:5174/docs/ curl-args
    fi
    ;;
esac
`
			for _, tool := range []string{"air", "npm", "curl", "go"} {
				write(tool, stub)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "make", "-s", tc.target, "AIR_BIN="+filepath.Join(dir, "air"), "NPM="+filepath.Join(dir, "npm"), "CURL="+filepath.Join(dir, "curl"), "GO="+filepath.Join(dir, "go"))
			cmd.Dir = dir
			cmd.WaitDelay = time.Second
			overrides := map[string]string{
				"NO_PROXY": "example.com", "no_proxy": "example.com", "NODE_USE_ENV_PROXY": "1",
				"GOPROXY": "https://go-proxy.example.com", "TEST_DEV_TARGET": tc.target,
			}
			for _, key := range cleared {
				overrides[key] = "http://127.0.0.1:1"
			}
			for _, env := range os.Environ() {
				key, _, _ := strings.Cut(env, "=")
				if _, replaced := overrides[key]; replaced || key == "MAKEFLAGS" || key == "MAKEOVERRIDES" {
					continue
				}
				cmd.Env = append(cmd.Env, env)
			}
			for key, value := range overrides {
				cmd.Env = append(cmd.Env, key+"="+value)
			}
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("make %s failed: %v\n%s", tc.target, err, output)
			}
			for _, tool := range tc.tools {
				data, err := os.ReadFile(filepath.Join(dir, tool+"-env"))
				if err != nil {
					t.Fatal(err)
				}
				environment := make(map[string]string)
				for _, line := range strings.Split(string(data), "\n") {
					key, value, _ := strings.Cut(line, "=")
					environment[key] = value
				}
				for key, original := range overrides {
					want := original
					if tc.direct {
						switch key {
						case "NO_PROXY", "no_proxy":
							want = "*"
						case "NODE_USE_ENV_PROXY":
							want = "0"
						case "GOPROXY", "TEST_DEV_TARGET":
						default:
							want = ""
						}
					}
					if got := environment[key]; got != want {
						t.Errorf("%s environment %s = %q, want %q", tool, key, got, want)
					}
				}
			}

			if tc.target == "dev" || tc.target == "docs-dev" {
				data, err := os.ReadFile(filepath.Join(dir, "docs-args"))
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(data), "--port\n5174\n--strictPort\n--base\n/docs/\n") {
					t.Fatalf("unexpected documentation arguments: %s", data)
				}
			}
			if tc.target == "dev" {
				data, err := os.ReadFile(filepath.Join(dir, "curl-args"))
				if err != nil {
					t.Fatal(err)
				}
				args := string(data)
				if !strings.HasPrefix(args, "--noproxy\n*\n") || !strings.Contains(args, "http://127.0.0.1:8080/readyz\n") || !strings.Contains(args, "http://127.0.0.1:5174/docs/\n") {
					t.Errorf("unexpected readiness probe arguments: %q", args)
				}
			}
		})
	}
}
