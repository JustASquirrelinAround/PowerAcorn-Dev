// Package ui exposes the same local brand asset to Go and the dashboard.
package ui

import _ "embed"

//go:embed public/favicon.png
var powerMark string

func PowerMarkPNG() string { return powerMark }
