//go:build js && wasm

// Command pairwasm exposes the Go decoder to JavaScript as pairDecode(bytes).
// Call close() on the returned handle when finished with the file.
package main

import (
	"syscall/js"

	"github.com/leaanthony/pair"
)

func names(s []string) js.Value {
	a := js.Global().Get("Array").New()
	for _, v := range s {
		a.Call("push", v)
	}
	return a
}

func main() {
	// Register the bridge callbacks once. Per-file js.FuncOf closures would
	// keep every decoded file alive even after JavaScript drops the handle.
	files := make(map[int]*pair.File)
	nextID := 0
	size := js.FuncOf(func(_ js.Value, a []js.Value) any {
		f := files[a[0].Int()]
		if f == nil {
			return js.Global().Get("Error").New("pair: file closed")
		}
		i := a[1].Int()
		if i < 0 || i >= len(f.Images) {
			return js.Global().Get("Error").New("pair: no such image")
		}
		w, h := f.Size(i)
		return []any{w, h}
	})
	rgba := js.FuncOf(func(_ js.Value, a []js.Value) any {
		f := files[a[0].Int()]
		if f == nil {
			return js.Global().Get("Error").New("pair: file closed")
		}
		p, err := f.RGBA(a[1].Int(), a[2].Int())
		if err != nil {
			return js.Global().Get("Error").New(err.Error())
		}
		u := js.Global().Get("Uint8ClampedArray").New(len(p))
		js.CopyBytesToJS(u, p)
		return u
	})
	var registry js.Value
	closeFile := js.FuncOf(func(this js.Value, a []js.Value) any {
		delete(files, a[0].Int())
		if registry.Truthy() && this.Type() == js.TypeObject {
			registry.Call("unregister", this)
		}
		return nil
	})
	// Best effort for old clients. Explicit close works without a GC cycle.
	if ctor := js.Global().Get("FinalizationRegistry"); ctor.Type() == js.TypeFunction {
		registry = ctor.New(closeFile)
	}
	js.Global().Set("pairDecode", js.FuncOf(func(_ js.Value, args []js.Value) any {
		b := make([]byte, args[0].Get("length").Int())
		js.CopyBytesToGo(b, args[0])
		f, err := pair.Decode(b)
		if err != nil {
			return js.Global().Get("Error").New(err.Error())
		}
		nextID++
		files[nextID] = f
		o := js.Global().Get("Object").New()
		o.Set("modes", names(f.Modes))
		o.Set("images", names(f.Images))
		// A detached method also keeps its handle alive until it is closed.
		o.Set("size", size.Call("bind", o, nextID))
		o.Set("rgba", rgba.Call("bind", o, nextID))
		o.Set("close", closeFile.Call("bind", o, nextID))
		if registry.Truthy() {
			registry.Call("register", o, nextID, o)
		}
		return o
	}))
	select {}
}
