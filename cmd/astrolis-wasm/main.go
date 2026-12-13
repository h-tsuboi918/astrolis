//go:build js && wasm

package main

import (
	"syscall/js"

	"github.com/h-tsuboi918/astrolis/internal/demo"
)

func main() {
	engine := demo.New()
	dispatch := js.FuncOf(func(_ js.Value, args []js.Value) any {
		status, contentType, body := engine.Handle(args[0].String(), args[1].String(), args[2].String(), args[3].String())
		return map[string]any{"status": status, "contentType": contentType, "body": body}
	})
	defer dispatch.Release()
	js.Global().Set("__astrolisDemoDispatch", dispatch)
	select {}
}
