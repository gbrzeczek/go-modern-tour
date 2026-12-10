//go:build js && wasm

// Command analysis is the WebAssembly entry point for the in-browser language
// server. It exposes JS globals for the worker glue:
//
//	lspliteSend(msg string) string    — handle a client message, return the reply ("" for notifications)
//	lspliteSetTypeData(u8 Uint8Array) — install the type-data archive; returns an error string or ""
//	lspliteSetImportIndex(u8 Uint8Array) — install the auto-import index; returns an error string or ""
//	lspliteDocsNeeded(msg string) string — the package whose doc file msg needs first ("" if none)
//	lspliteSetDocs(u8 Uint8Array)     — install one package's doc file; returns an error string or ""
//	lspliteOnNotify = fn(msg)         — set by JS; receives server-initiated messages
//	lspliteReady()                    — called by Go once the globals above exist
package main

import (
	"strings"
	"syscall/js"

	"go-modernized-tour/analysis/lsplite"
)

func main() {
	srv := lsplite.New(func(msg string) {
		if cb := js.Global().Get("lspliteOnNotify"); cb.Type() == js.TypeFunction {
			cb.Invoke(msg)
		}
	})
	js.Global().Set("lspliteSend", js.FuncOf(func(_ js.Value, args []js.Value) any {
		return srv.Handle(args[0].String())
	}))
	js.Global().Set("lspliteSetTypeData", js.FuncOf(func(_ js.Value, args []js.Value) any {
		data := make([]byte, args[0].Get("length").Int())
		js.CopyBytesToGo(data, args[0])
		if err := srv.SetTypeData(data); err != nil {
			return err.Error()
		}
		return ""
	}))
	js.Global().Set("lspliteSetImportIndex", js.FuncOf(func(_ js.Value, args []js.Value) any {
		data := make([]byte, args[0].Get("length").Int())
		js.CopyBytesToGo(data, args[0])
		if err := srv.SetImportIndex(data); err != nil {
			return err.Error()
		}
		return ""
	}))
	js.Global().Set("lspliteDocsNeeded", js.FuncOf(func(_ js.Value, args []js.Value) any {
		return srv.DocsNeeded(args[0].String())
	}))
	js.Global().Set("lspliteDocsPrefetch", js.FuncOf(func(_ js.Value, _ []js.Value) any {
		return strings.Join(srv.DocsPrefetch(), "\n")
	}))
	js.Global().Set("lspliteSetDocs", js.FuncOf(func(_ js.Value, args []js.Value) any {
		data := make([]byte, args[0].Get("length").Int())
		js.CopyBytesToGo(data, args[0])
		if err := srv.SetDocs(data); err != nil {
			return err.Error()
		}
		return ""
	}))
	js.Global().Call("lspliteReady")
	select {} // keep the Go runtime alive
}
