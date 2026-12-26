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
		if name == "package-plugins.sh" {
			stub += `if [ -n "$MEERKIT_PLUGIN_SIGN_KEY" ]; then printf '%s\n' "$MEERKIT_PLUGIN_SIGN_KEY" "$MEERKIT_PLUGIN_KEY_ID"; fi`
		}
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
		{"plugins defaults", []string{"package-plugins"}, "dist/plugins\n" + all + "\nkeys/meerkit-official.private.key\nmeerkit-official"},
		{"plugins unsigned", []string{"package-plugins", "UNSIGNED=1"}, "dist/plugins\n" + all},
		{"plugins custom", []string{"package-plugins", "SIGN_KEY=custom key", "KEY_ID=test"}, "dist/plugins\n" + all + "\ncustom key\ntest"},
		{"single plugin override", []string{"package-plugin", "PLUGIN=plugins/network", "TARGETS=windows/amd64"}, "--plugin\nplugins/network\n--output\ndist/plugins\n--targets\nwindows/amd64\n--sign-key\nkeys/meerkit-official.private.key\n--key-id\nmeerkit-official"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("make", append([]string{"-s", "-C", dir}, tc.args...)...)
			for _, env := range os.Environ() {
				switch key, _, _ := strings.Cut(env, "="); key {
				case "TARGETS", "MAKEFLAGS", "KEY_PREFIX", "KEY_ID", "SIGN_KEY", "UNSIGNED", "MEERKIT_PLUGIN_SIGN_KEY", "MEERKIT_PLUGIN_KEY_ID":
					continue
				}
				cmd.Env = append(cmd.Env, env)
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
