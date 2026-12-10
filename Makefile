GOROOT := $(shell go env GOROOT)
WASM_OUT := web/src/lsp/analysis.wasm
TYPEDATA_OUT := web/src/lsp/typedata.bin
IMPORTS_OUT := web/src/lsp/imports.json
DOCS_OUT := web/src/lsp/docs
GOPLS_VERSION := v0.20.0
GOPLS := $(shell go env GOPATH)/bin/gopls

.PHONY: setup wasm dev build test check clean gopls baseline floor harness-full content content-check deploy-check

setup: ## install JS deps and build the WASM language server
	cd web && npm ci
	$(MAKE) wasm

wasm: ## build the Go language server to WebAssembly, plus its type data, auto-import index and docs
	cp "$(GOROOT)/lib/wasm/wasm_exec.js" web/src/lsp/wasm_exec.js
	cd analysis && GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o ../$(WASM_OUT) ./cmd/analysis
	cd analysis && go run ./cmd/gendata -o ../$(TYPEDATA_OUT) -imports ../$(IMPORTS_OUT) -docs ../$(DOCS_OUT)

dev: wasm ## run the dev server (http://localhost:5173)
	cd web && npm run dev

build: wasm ## production build into web/dist
	cd web && npm run build

test: wasm ## Go unit tests + TS typecheck (wasm first: the worker imports its outputs)
	cd analysis && go vet ./... && go test ./...
	cd analysis && GOOS=js GOARCH=wasm go vet ./cmd/analysis
	cd analysis && go run ./cmd/complharness
	cd web && npm run typecheck

gopls: ## install the gopls release the completion baseline was recorded with
	GOTOOLCHAIN=local go install golang.org/x/tools/gopls@$(GOPLS_VERSION)

baseline: gopls ## rerun gopls on the completion cases and rewrite the baseline
	cd analysis && go run ./cmd/complharness -gopls $(GOPLS) -update

floor: ## record lsplite's completion scores as the floor `make test` enforces
	cd analysis && go run ./cmd/complharness -record-floor

harness-full: wasm gopls ## completion harness with live gopls (+ the real Tour if TOUR_DIR is set)
	cd analysis && go run ./cmd/complharness -gopls $(GOPLS) -strict
	@if [ -n "$(TOUR_DIR)" ]; then cd analysis && go run ./cmd/complharness -gopls $(GOPLS) -tour "$(TOUR_DIR)"; fi

content: ## convert the pinned Tour of Go into web/src/content (the output is committed)
	cd analysis && go run ./cmd/gencontent

content-check: ## fail if the committed content differs from a fresh conversion (downloads x/website, ~170 MB)
	cd analysis && go run ./cmd/gencontent -check

deploy-check: ## the deploy images must use the Go toolchain pinned in analysis/go.mod (Run must match the editor)
	@want=$$(sed -n 's/^toolchain go//p' analysis/go.mod); \
	for f in deploy/web/Dockerfile deploy/playground/Dockerfile; do \
		got=$$(sed -n 's/^ARG GO_VERSION=//p' $$f); \
		if [ "$$got" != "$$want" ]; then echo "$$f: GO_VERSION=$$got, analysis/go.mod has toolchain go$$want" >&2; exit 1; fi; \
	done; \
	tour=$$(sed -n 's/^[[:space:]]*golang.org\/x\/tour //p' analysis/go.mod); \
	got=$$(sed -n 's/^ARG TOUR_VERSION=//p' deploy/playground/Dockerfile); \
	if [ "$$got" != "$$tour" ]; then echo "deploy/playground/Dockerfile: TOUR_VERSION=$$got, analysis/go.mod has golang.org/x/tour $$tour" >&2; exit 1; fi; \
	echo "deploy images use go$$want and golang.org/x/tour $$tour"

check: test build

clean:
	rm -rf web/dist $(WASM_OUT) $(TYPEDATA_OUT) $(IMPORTS_OUT) $(DOCS_OUT) web/src/lsp/wasm_exec.js
