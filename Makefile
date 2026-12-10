GOROOT := $(shell go env GOROOT)
WASM_OUT := web/src/lsp/analysis.wasm

.PHONY: setup wasm dev build test check clean

setup: ## install JS deps and build the WASM language server
	cd web && npm ci
	$(MAKE) wasm

wasm: ## build the Go language server to WebAssembly
	cp "$(GOROOT)/lib/wasm/wasm_exec.js" web/src/lsp/wasm_exec.js
	cd analysis && GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o ../$(WASM_OUT) ./cmd/analysis

dev: wasm ## run the dev server (http://localhost:5173)
	cd web && npm run dev

build: wasm ## production build into web/dist
	cd web && npm run build

test: ## Go unit tests + TS typecheck
	cd analysis && go vet ./... && go test ./...
	cd analysis && GOOS=js GOARCH=wasm go vet ./cmd/analysis
	cd web && npm run typecheck

check: test build

clean:
	rm -rf web/dist $(WASM_OUT) web/src/lsp/wasm_exec.js
