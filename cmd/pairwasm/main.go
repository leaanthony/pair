//go:build js && wasm

// Command pairwasm exposes the Go decoder to JavaScript as pairDecode(bytes).
package main

import (
	"syscall/js"

	"github.com/leaanthony/pair"
)

func main() {
	js.Global().Set("pairDecode", js.FuncOf(func(_ js.Value, args []js.Value) any {
		b := make([]byte, args[0].Get("length").Int())
		js.CopyBytesToGo(b, args[0])
		f, err := pair.Decode(b)
		if err != nil {
			return js.Global().Get("Error").New(err.Error())
		}
		names := func(s []string) js.Value {
			a := js.Global().Get("Array").New()
			for _, v := range s {
				a.Call("push", v)
			}
			return a
		}
		o := js.Global().Get("Object").New()
		o.Set("modes", names(f.Modes))
		o.Set("images", names(f.Images))
		o.Set("size", js.FuncOf(func(_ js.Value, a []js.Value) any {
			w, h := f.Size(a[0].Int())
			r := js.Global().Get("Array").New()
			r.Call("push", w, h)
			return r
		}))
		o.Set("rgba", js.FuncOf(func(_ js.Value, a []js.Value) any {
			p, err := f.RGBA(a[0].Int(), a[1].Int())
			if err != nil {
				return js.Global().Get("Error").New(err.Error())
			}
			u := js.Global().Get("Uint8ClampedArray").New(len(p))
			js.CopyBytesToJS(u, p)
			return u
		}))
		return o
	}))
	select {}
}
