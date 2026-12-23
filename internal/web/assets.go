package web

import (
	"bytes"
	"compress/gzip"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"sync"
)

// Only immutable embedded CSS and JS can enter this bounded cache. Never
// compress HTML or dynamic replies with session or user data.
var compressedAssets sync.Map

func serveStatic(w http.ResponseWriter, r *http.Request, files fs.FS, name string) {
	kind := map[string]string{".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8"}[path.Ext(name)]
	if kind != "" {
		w.Header().Add("Vary", "Accept-Encoding")
		// Only accept explicit, unqualified gzip. Preserve range handling
		// and the identity representation for clients with preference weights.
		if r.Header.Get("Range") == "" && acceptsGzip(r.Header.Values("Accept-Encoding")) {
			build := sync.OnceValue(func() []byte {
				raw, err := fs.ReadFile(files, name)
				if err != nil {
					return nil
				}
				var buf bytes.Buffer
				writer := gzip.NewWriter(&buf)
				if _, err = writer.Write(raw); err != nil || writer.Close() != nil || buf.Len() >= len(raw) {
					return nil
				}
				return buf.Bytes()
			})
			v, _ := compressedAssets.LoadOrStore(name, build)
			if data := v.(func() []byte)(); data != nil {
				w.Header().Set("Content-Type", kind)
				w.Header().Set("Content-Encoding", "gzip")
				_, _ = w.Write(data)
				return
			}
		}
	}
	http.ServeFileFS(w, r, files, name)
}
func acceptsGzip(values []string) bool {
	found := false
	for _, line := range values {
		for _, item := range strings.Split(line, ",") {
			name, _, params := strings.Cut(strings.TrimSpace(item), ";")
			if strings.EqualFold(strings.TrimSpace(name), "gzip") {
				if params {
					return false
				}
				found = true
			}
		}
	}
	return found
}
