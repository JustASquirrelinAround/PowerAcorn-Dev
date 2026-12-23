package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"net/http/httptest"
	"testing"
)

func TestAssetNegotiation(t *testing.T) {
	files, err := fs.Sub(assets, "dist")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"signin.css", "index.html", "favicon.png"} {
		expected, err := fs.ReadFile(files, name)
		if err != nil {
			t.Fatal(err)
		}
		for _, encoding := range []string{"br, gzip", "gzip;q=0", "gzip, gzip;q=0", ""} {
			req := httptest.NewRequest("GET", "https://localhost/resource", nil)
			req.Header.Set("Accept-Encoding", encoding)
			res := httptest.NewRecorder()
			serveStatic(res, req, files, name)
			data := res.Body.Bytes()
			compressed := res.Header().Get("Content-Encoding") == "gzip"
			if compressed != (encoding == "br, gzip" && name == "signin.css") {
				t.Fatal(name, encoding)
			}
			if compressed {
				if len(data) >= len(expected) || res.Header().Get("Vary") != "Accept-Encoding" {
					t.Fatal("negotiation")
				}
				reader, e := gzip.NewReader(bytes.NewReader(data))
				if e != nil {
					t.Fatal(e)
				}
				data, e = io.ReadAll(reader)
				if e != nil {
					t.Fatal(e)
				}
				reader.Close()
			}
			if !bytes.Equal(data, expected) {
				t.Fatal(name, encoding)
			}
		}
	}
}
