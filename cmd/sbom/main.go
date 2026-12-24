// Command sbom reads a packaged Go executable without running it. The release
// script compares both architectures before publishing a shared CycloneDX file.
package main

import (
	"debug/buildinfo"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"

	app "poweracorn/internal/buildinfo"
)

func component(c app.Component) map[string]any {
	name, group := c.Name, ""
	purl := "pkg:golang/" + name + "@" + c.Version
	if c.Group == "Dashboard" {
		purl = "pkg:npm/" + strings.Replace(name, "@", "%40", 1) + "@" + c.Version
		if prefix, leaf, ok := strings.Cut(name, "/"); ok {
			group, name = prefix, leaf
		}
	} else if name == "SQLite" {
		purl = "pkg:generic/sqlite@" + c.Version
	} else if name == "Go" {
		purl = "pkg:golang/stdlib@" + strings.TrimPrefix(c.Version, "go")
	}
	license := "id"
	if c.License == "Public domain" {
		license = "name"
	}
	item := map[string]any{
		"type": "library", "name": name, "version": c.Version, "purl": purl, "bom-ref": purl,
		"licenses": []any{map[string]any{"license": map[string]string{license: c.License}}},
	}
	if group != "" {
		item["group"] = group
	}
	return item
}

func main() {
	if len(os.Args) != 4 {
		log.Fatal("usage: sbom EXECUTABLE VERSION SOURCE_COMMIT")
	}
	info, err := buildinfo.ReadFile(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	if info.Path != "poweracorn/cmd/poweracorn" {
		log.Fatal("unexpected executable")
	}
	var parts []any
	for _, c := range app.Components(info) {
		if c.License == "Unknown" || c.Version == "" || c.Version == "(devel)" {
			log.Fatalf("review version and license for %s", c.Name)
		}
		parts = append(parts, component(c))
	}
	doc := map[string]any{
		"bomFormat": "CycloneDX", "specVersion": "1.6", "version": 1,
		"metadata": map[string]any{"component": map[string]any{
			"type": "application", "name": "PowerAcorn", "version": os.Args[2],
			"externalReferences": []map[string]string{{"type": "vcs", "url": "https://github.com/JustASquirrelinAround/PowerAcorn-Dev/commit/" + os.Args[3]}},
		}},
		"components": parts,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		log.Fatal(fmt.Errorf("write SBOM: %w", err))
	}
}
