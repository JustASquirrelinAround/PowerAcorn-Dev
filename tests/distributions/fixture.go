//go:build distrofixture

// Local release mirror and online-only UPS for the offline systemd test.
// Neither listener nor the disposable signing key ships in a release.
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"poweracorn/internal/monitor"
)

func main() {
	kind, err := os.ReadFile("/run/systemd/container")
	if err != nil || strings.TrimSpace(string(kind)) != "systemd-nspawn" {
		log.Fatal("test guest only")
	}
	if os.Args[1] == "nut" {
		serveUPS()
		return
	}
	const project = "/JustASquirrelinAround/PowerAcorn/releases"
	tag := os.Args[1]
	mux := http.NewServeMux()
	var assets []string
	for i, name := range []string{"SHA256SUMS", "SHA256SUMS.sig", "install-bundle.sh", "poweracorn-linux-amd64.tar.gz", "poweracorn-linux-arm64.tar.gz"} {
		assets = append(assets, fmt.Sprintf(`{"id":%d,"name":%q,"state":"uploaded"}`, i+1, name))
		file := func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, "packages/"+name) }
		mux.HandleFunc(fmt.Sprintf("/repos%s/assets/%d", project, i+1), file)
		mux.HandleFunc(project+"/download/"+tag+"/"+name, file)
	}
	mux.HandleFunc("/repos"+project, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `[{"tag_name":%q,"id":1,"draft":false,"prerelease":%t,"published_at":"2026-01-01T00:00:00Z","assets":[%s]}]`, tag, strings.Contains(tag, "-preview."), strings.Join(assets, ","))
	})
	mux.HandleFunc("/install.sh", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, "public.sh") })
	server := http.Server{Addr: "127.0.0.1:8443", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServeTLS("mirror.crt", "mirror.key"))
}

func serveUPS() {
	l, err := net.Listen("tcp", "127.0.0.1:3493")
	if err != nil {
		log.Fatal(err)
	}
	sim := &monitor.Simulator{}
	for {
		c, err := l.Accept()
		if err != nil {
			log.Fatal(err)
		}
		go func() {
			defer c.Close()
			pipe, err := sim.Connect(context.Background())
			if err != nil {
				return
			}
			defer pipe.Close()
			go io.Copy(c, pipe)
			_, _ = io.Copy(pipe, c)
		}()
	}
}
