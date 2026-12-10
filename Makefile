GOROOT := $(shell go env GOROOT)
WASM_OUT := web/src/lsp/analysis.wasm
TYPEDATA_OUT := web/src/lsp/typedata.bin

.PHONY: setup wasm dev build test check clean

setup: ## install JS deps and build the WASM language server
	cd web && npm ci
	$(MAKE) wasm

wasm: ## build the Go language server to WebAssembly, plus its type data
	cp "$(GOROOT)/lib/wasm/wasm_exec.js" web/src/lsp/wasm_exec.js
	cd analysis && GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o ../$(WASM_OUT) ./cmd/analysis
	cd analysis && go run ./cmd/gendata -o ../$(TYPEDATA_OUT)

dev: wasm ## run the dev server (http://localhost:5173)
	cd web && npm run dev

build: wasm ## production build into web/dist
	cd web && npm run build

test: wasm ## Go unit tests + TS typecheck (wasm first: the worker imports its outputs)
	cd analysis && go vet ./... && go test ./...
	cd analysis && GOOS=js GOARCH=wasm go vet ./cmd/analysis
	cd web && npm run typecheck

check: test build

clean:
	rm -rf web/dist $(WASM_OUT) $(TYPEDATA_OUT) web/src/lsp/wasm_exec.js
