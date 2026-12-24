package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMakePackageTargets(t *testing.T) {
	makefile, err := os.ReadFile("../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "scripts"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), makefile, 0644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"package.sh", "package-plugins.sh"} {
		stub := "#!/bin/sh\nprintf '%s\\n' \"$@\"\n"
		if err := os.WriteFile(filepath.Join(dir, "scripts", name), []byte(stub), 0755); err != nil {
			t.Fatal(err)
		}
	}
	const all = "darwin/amd64,darwin/arm64,linux/amd64,linux/arm64,windows/amd64,windows/arm64"
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"package defaults", []string{"package"}, "dist/releases\n" + all},
		{"package release defaults", []string{"package-release"}, "dist/releases\n" + all},
		{"release override", []string{"release", "TARGETS=linux/arm64", "RELEASE_OUTPUT=out"}, "out\nlinux/arm64"},
		{"browser defaults", []string{"package-browser", "GO=echo"}, "run ./cmd/browserpack --output dist/browser-extension"},
		{"browser override", []string{"package-browser", "GO=echo", "BROWSER_OUTPUT=out"}, "run ./cmd/browserpack --output out"},
		{"plugins defaults", []string{"package-plugins"}, "dist/plugins\n" + all},
		{"single plugin override", []string{"package-plugin", "PLUGIN=plugins/network", "TARGETS=windows/amd64"}, "--plugin\nplugins/network\n--output\ndist/plugins\n--targets\nwindows/amd64"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("make", append([]string{"-s", "-C", dir}, tc.args...)...)
			for _, env := range os.Environ() {
				if !strings.HasPrefix(env, "TARGETS=") && !strings.HasPrefix(env, "MAKEFLAGS=") {
					cmd.Env = append(cmd.Env, env)
				}
			}
			cmd.Env = append(cmd.Env, "MEERKIT_PLUGIN_SIGN_KEY=", "MEERKIT_PLUGIN_KEY_ID=")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("make failed: %v\n%s", err, out)
			}
			if got := strings.TrimSpace(string(out)); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
