SHELL := /bin/bash

GO ?= go
GOCACHE ?= /tmp/gocache
GOFILES := $(shell find . -name '*.go' -type f -not -path './.omx/*' -not -path './vendor/*' | sort)

.PHONY: fmt fmt-check test build vet race pressure govulncheck gosec security staticcheck verify docs-check release-gate ci

fmt:
	gofmt -w $(GOFILES)

fmt-check:
	@test -z "$$(gofmt -l $(GOFILES))" || (echo 'gofmt changes required:' && gofmt -l $(GOFILES) && exit 1)

test:
	mkdir -p $(GOCACHE) && GOCACHE=$(GOCACHE) $(GO) test ./...

build:
	mkdir -p $(GOCACHE) && GOCACHE=$(GOCACHE) $(GO) build ./...

vet:
	mkdir -p $(GOCACHE) && GOCACHE=$(GOCACHE) $(GO) vet ./...

race:
	mkdir -p $(GOCACHE) && GOCACHE=$(GOCACHE) $(GO) test -race ./...

pressure:
	mkdir -p $(GOCACHE) && GOCACHE=$(GOCACHE) $(GO) test ./tests/pressure -run Test -bench Benchmark -benchmem -benchtime=100x

govulncheck:
	mkdir -p $(GOCACHE) /tmp/gobin /tmp/xdg-cache && GOCACHE=$(GOCACHE) GOBIN=/tmp/gobin XDG_CACHE_HOME=/tmp/xdg-cache GOPROXY=https://proxy.golang.org,direct $(GO) run golang.org/x/vuln/cmd/govulncheck@latest ./...

gosec:
	mkdir -p $(GOCACHE) /tmp/gobin /tmp/xdg-cache && GOCACHE=$(GOCACHE) GOBIN=/tmp/gobin XDG_CACHE_HOME=/tmp/xdg-cache GOPROXY=https://proxy.golang.org,direct $(GO) run github.com/securego/gosec/v2/cmd/gosec@latest ./...

security: govulncheck gosec

staticcheck:
	mkdir -p $(GOCACHE) /tmp/gobin /tmp/xdg-cache && GOCACHE=$(GOCACHE) GOBIN=/tmp/gobin XDG_CACHE_HOME=/tmp/xdg-cache GOPROXY=https://proxy.golang.org,direct $(GO) run honnef.co/go/tools/cmd/staticcheck@latest ./...

docs-check:
	@test -f LICENSE
	@test -f README.md
	@test -f CONTRIBUTING.md
	@test -f CODE_OF_CONDUCT.md
	@test -f SECURITY.md
	@test -f SUPPORT.md
	@test -f .github/CODEOWNERS
	@test -f docs/public/常见问题.md
	@test -f docs/public/项目边界与非目标.md
	@test -f docs/public/仓库使用与协作说明.md
	@test -f .github/ISSUE_TEMPLATE/bug_report.md
	@test -f .github/ISSUE_TEMPLATE/feature_request.md
	@test -f .github/pull_request_template.md
	@test -f docs/release/release-checklist.md
	@test -f docs/release/pre-release-runbook.md
	@test -f docs/release/final-v1.0.0-checklist.md
	@test -f docs/release/github-release-notes-v1.0.0.md
	@test -f docs/reference/api.md
	@test -f docs/reference/configuration.md
	@test -f docs/runbooks/deployment.md
	@test -f docs/runbooks/backup-restore.md
	@test -f docs/runbooks/rollback.md
	@test -f docs/runbooks/v0.6.0-pressure-hardening.md
	@test -f CHANGELOG.md
	@test -f VERSION

verify: fmt-check test build vet docs-check

release-gate: verify race pressure staticcheck security

ci: verify race
