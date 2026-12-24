package scripts

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackageStableArchives(t *testing.T) {
	for _, command := range []string{"sh", "make", "tar", "zip"} {
		if _, err := exec.LookPath(command); err != nil {
			t.Skipf("%s is required: %v", command, err)
		}
	}
	dir := t.TempDir()
	write := func(name, contents string, mode os.FileMode) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), mode); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"Makefile", "scripts/package.sh"} {
		contents, err := os.ReadFile(filepath.Join("..", name))
		if err != nil {
			t.Fatal(err)
		}
		write(name, string(contents), 0755)
	}
	for _, name := range []string{"README.md", "README.en.md", "LICENSE", "config.example.yaml"} {
		write(name, "fixture\n", 0644)
	}
	write("bin/npm", "#!/bin/sh\nexit 0\n", 0755)
	write("bin/git", `#!/bin/sh
case "$1" in
  describe) cat fixture-version ;;
  rev-parse) cat fixture-commit ;;
  *) exit 1 ;;
esac
`, 0755)
	write("bin/go", `#!/bin/sh
set -eu
args="$*"
while [ "$#" -gt 0 ]; do
  if [ "$1" = "-o" ]; then
    printf '%s\n' "$args" > "$2"
    exit 0
  fi
  shift
done
exit 1
`, 0755)
	write("scripts/package-plugins.sh", `#!/bin/sh
set -eu
printf 'current plugin\n' > "$1/current.txt"
if [ "$(cat fixture-version)" = "abc1234-dirty" ]; then
  printf 'obsolete plugin\n' > "$1/obsolete.txt"
fi
`, 0755)

	targets := []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64", "windows/arm64"}
	for _, build := range []struct {
		name, describe, commit, version string
	}{
		{"initial", "abc1234-dirty", strings.Repeat("a", 40), ""},
		{"new commit", "def5678", strings.Repeat("b", 40), ""},
		{"explicit version", "v1.2.3-2-gdef5678", strings.Repeat("b", 40), "v1.2.3"},
		{"without git metadata", "", "", ""},
	} {
		t.Run(build.name, func(t *testing.T) {
			write("fixture-version", build.describe, 0644)
			write("fixture-commit", build.commit, 0644)
			if build.commit == "" {
				// Simulate Git being unavailable without consulting the real repository.
				write("bin/git", "#!/bin/sh\nexit 1\n", 0755)
			}
			cmd := exec.Command("make", "-s", "package", "RELEASE_OUTPUT=release output", "TARGETS="+strings.Join(targets, ","), "VERSION="+build.version)
			cmd.Dir = dir
			for _, env := range os.Environ() {
				key, _, _ := strings.Cut(env, "=")
				switch key {
				case "PATH", "MEERKIT_VERSION", "MEERKIT_PLUGIN_SIGN_KEY", "MEERKIT_PLUGIN_KEY_ID", "MAKEFLAGS", "MAKEOVERRIDES", "SIGN_KEY", "KEY_ID":
					continue
				}
				cmd.Env = append(cmd.Env, env)
			}
			cmd.Env = append(cmd.Env, "PATH="+filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("make package failed: %v\n%s", err, out)
			}
			version, commit := build.version, build.commit
			if version == "" {
				version = build.describe
			}
			if version == "" {
				version = "dev"
			}
			if commit == "" {
				commit = "unknown"
			}
			entries, err := os.ReadDir(filepath.Join(dir, "release output"))
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != len(targets) {
				t.Fatalf("got %d archives, want %d", len(entries), len(targets))
			}
			for _, target := range targets {
				name := "meerkit-" + strings.ReplaceAll(target, "/", "-")
				ext, binary := ".tar.gz", "meerkit"
				if strings.HasPrefix(target, "windows/") {
					ext, binary = ".zip", "meerkit.exe"
				}
				files := readReleaseArchive(t, filepath.Join(dir, "release output", name+ext))
				want := fmt.Sprintf("version=%s\ngit_commit=%s\ntarget=%s\n", version, commit, target)
				if got := files[name+"/BUILD_INFO.txt"]; got != want {
					t.Errorf("%s build information = %q, want %q", target, got, want)
				}
				if !strings.Contains(files[name+"/"+binary], "-X main.version="+version) {
					t.Errorf("%s host build did not receive version %q", target, version)
				}
				for _, file := range []string{"README.md", "README.en.md", "LICENSE", "config.example.yaml", "plugins/current.txt"} {
					if _, ok := files[name+"/"+file]; !ok {
						t.Errorf("%s missing %s", target, file)
					}
				}
				for path := range files {
					if !strings.HasPrefix(path, name+"/") {
						t.Errorf("unexpected archive path %q", path)
					}
				}
				if _, ok := files[name+"/plugins/obsolete.txt"]; ok && build.name != "initial" {
					t.Errorf("%s retained an obsolete file after rebuilding", target)
				}
			}
		})
	}
}

func readReleaseArchive(t *testing.T, path string) map[string]string {
	t.Helper()
	files := make(map[string]string)
	readFile := func(name string, reader io.Reader) {
		t.Helper()
		data, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = string(data)
	}
	if strings.HasSuffix(path, ".zip") {
		archive, err := zip.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		defer archive.Close()
		for _, file := range archive.File {
			if file.FileInfo().IsDir() {
				continue
			}
			reader, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			readFile(file.Name, reader)
			reader.Close()
		}
		return files
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	compressed, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer compressed.Close()
	archive := tar.NewReader(compressed)
	for {
		header, err := archive.Next()
		if err == io.EOF {
			return files
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Typeflag == tar.TypeReg {
			readFile(header.Name, archive)
		}
	}
}
