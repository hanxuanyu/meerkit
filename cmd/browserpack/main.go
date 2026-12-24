// Command browserpack packages the browser agent independently of host releases.
package main

import (
	"archive/zip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func main() {
	output := flag.String("output", "dist/browser-extension", "output directory")
	flag.Parse()
	path, err := packageBrowser("browser-extension", "LICENSE", *output)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(path)
}

func packageBrowser(source, license, output string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(source, "manifest.json"))
	if err != nil {
		return "", err
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return "", err
	}
	if !regexp.MustCompile(`^[0-9]+(?:\.[0-9]+){0,3}$`).MatchString(manifest.Version) {
		return "", fmt.Errorf("invalid extension version %q", manifest.Version)
	}
	if err := os.MkdirAll(output, 0755); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(output, ".browserpack-*.zip")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	archive := zip.NewWriter(file)
	add := func(name, path string) error {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("extension asset must be a regular file: %s", path)
		}
		reader, err := os.Open(path)
		if err != nil {
			return err
		}
		defer reader.Close()
		writer, err := archive.Create(name)
		if err != nil {
			return err
		}
		_, err = io.Copy(writer, reader)
		return err
	}
	for _, name := range []string{"manifest.json", "background.js", "popup.html", "popup.js", "options.html", "options.js", "styles.css"} {
		if err := add(name, filepath.Join(source, name)); err != nil {
			return "", err
		}
	}
	for _, dir := range []string{"content", "icons", "modules", "popup"} {
		err := filepath.WalkDir(filepath.Join(source, dir), func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				return nil
			}
			if strings.HasSuffix(entry.Name(), ".test.js") {
				return nil
			}
			relative, err := filepath.Rel(source, path)
			if err != nil {
				return err
			}
			return add(filepath.ToSlash(relative), path)
		})
		if err != nil {
			return "", err
		}
	}
	if err := add("LICENSE", license); err != nil {
		return "", err
	}
	if err := archive.Close(); err != nil {
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	destination := filepath.Join(output, "meerkit-browser-agent-"+manifest.Version+".zip")
	if err := os.Rename(file.Name(), destination); err != nil {
		return "", err
	}
	return destination, nil
}
