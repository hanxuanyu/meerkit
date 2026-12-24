package api

import (
	"io/fs"
	"net/http"
	"strings"
)

// serveDocumentation serves only the embedded VitePress output. Missing docs
// must never fall through to the management SPA or expose another embedded file.
func serveDocumentation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path == "/docs" {
		target := "/docs/"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusPermanentRedirect)
		return
	}
	documents, err := fs.Sub(frontendFS, "docs")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	asset := strings.TrimPrefix(r.URL.Path, "/docs/")
	if asset != "" && !fs.ValidPath(strings.TrimSuffix(asset, "/")) {
		http.NotFound(w, r)
		return
	}
	// cleanUrls pages are emitted as .html files by VitePress.
	if asset != "" && !strings.HasSuffix(asset, "/") {
		if info, err := fs.Stat(documents, asset); err != nil || info.IsDir() {
			if info, err := fs.Stat(documents, asset+".html"); err == nil && info.Mode().IsRegular() {
				asset += ".html"
			}
		}
	}
	request := r.Clone(r.Context())
	request.URL.Path = "/" + asset
	request.URL.RawPath = ""
	http.FileServer(http.FS(documents)).ServeHTTP(w, request)
}
