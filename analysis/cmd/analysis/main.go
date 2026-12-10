//go:build js && wasm

// Command analysis is the WebAssembly entry point for the in-browser language
// server. It exposes two JS globals for the worker glue:
//
//	lspliteSend(msg string) string  — handle a client message, return the reply ("" for notifications)
//	lspliteOnNotify = fn(msg)       — set by JS; receives server-initiated messages
package main

import (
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
	js.Global().Call("lspliteReady")
	select {} // keep the Go runtime alive
}
