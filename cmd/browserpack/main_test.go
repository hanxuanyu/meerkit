package main

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPackageBrowser(t *testing.T) {
	source := filepath.Join("..", "..", "browser-extension")
	output := t.TempDir()
	for range 2 {
		path, err := packageBrowser(source, "../../LICENSE", output)
		if err != nil {
			t.Fatal(err)
		}
		archive, err := zip.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		files := map[string]*zip.File{}
		for _, file := range archive.File {
			files[file.Name] = file
		}
		for _, name := range []string{"manifest.json", "background.js", "modules/config.js", "content/selector-inspector.js", "icons/meerkit.png", "popup/status.js", "LICENSE"} {
			if files[name] == nil {
				t.Errorf("missing %s", name)
			}
		}
		for _, name := range []string{"background.test.js", "tools/generate_icons.go", "README.md"} {
			if files[name] != nil {
				t.Errorf("unexpected %s", name)
			}
		}
		archive.Close()
	}
}

func TestPackageBrowserRejectsUnsafeVersion(t *testing.T) {
	source := t.TempDir()
	raw, _ := json.Marshal(map[string]string{"version": "../invalid"})
	if err := os.WriteFile(filepath.Join(source, "manifest.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := packageBrowser(source, "../../LICENSE", t.TempDir()); err == nil {
		t.Fatal("expected version error")
	}
}
