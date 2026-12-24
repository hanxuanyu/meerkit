package main

import (
	"io/fs"
	"os"
	"strings"
	"testing"
)

func TestEmbeddedDocumentation(t *testing.T) {
	home, err := embeddedFrontend.ReadFile("web/dist/docs/index.html")
	if err != nil {
		t.Fatal("build frontend and documentation with make frontend-build before testing", err)
	}
	if !strings.Contains(string(home), "/docs/assets/") {
		t.Fatal("documentation assets do not use /docs/ base")
	}
	if _, err := embeddedFrontend.ReadFile("web/dist/docs/guide/getting-started.html"); err != nil {
		t.Fatal(err)
	}
	if err := fs.WalkDir(os.DirFS("web/dist/docs"), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if _, err := embeddedFrontend.ReadFile("web/dist/docs/" + path); err != nil {
			t.Fatal(err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
