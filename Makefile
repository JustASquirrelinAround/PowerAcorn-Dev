.DEFAULT_GOAL := build
.PHONY: build test race vet fmt check ui verify-ui cross vuln browser isolation

isolation:
	packaging/check-isolation.sh

build: isolation
	CGO_ENABLED=0 go build -trimpath -o bin/poweracorn ./cmd/poweracorn

ui:
	cd ui && npm ci --ignore-scripts && npm run check && npm run build

browser: build
	cd ui && npm run test:e2e

verify-ui: ui
	git diff --exit-code -- internal/web/dist internal/buildinfo/dashboard.json
	test -z "$$(git ls-files --others --exclude-standard internal/web/dist)"

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -w cmd internal

check: isolation test race vet
	test -z "$$(gofmt -l cmd internal)"

cross: isolation
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o bin/poweracorn-amd64 ./cmd/poweracorn
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o bin/poweracorn-arm64 ./cmd/poweracorn

vuln:
	govulncheck ./...
	cd ui && npm audit --audit-level=high
