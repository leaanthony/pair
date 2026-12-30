package main

import (
	"image"
	"sync"
	"syscall"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// outlined is the kind of window that a line is. Windows paints all of it in one colour.
var outlined = sync.OnceValue(func() *uint16 {
	name, _ := syscall.UTF16PtrFromString("PAIRStudioOutline")
	self := call(kernel32, "GetModuleHandleW", 0)
	class := struct {
		Size, Style                                         uint32
		Proc                                                uintptr
		ClassExtra, WindowExtra                             int32
		Instance, Icon, Cursor, Background, Menu, Name, Low uintptr
	}{Proc: user32.NewProc("DefWindowProcW").Addr(), Instance: self, Name: uintptr(unsafe.Pointer(name)),
		Background: call(gdi32, "CreateSolidBrush", uintptr(red.R)|uintptr(red.G)<<8|uintptr(red.B)<<16)}
	class.Size = uint32(unsafe.Sizeof(class))
	call(user32, "RegisterClassExW", uintptr(unsafe.Pointer(&class)))
	return name
})

// outline has a line around a place on the screen until it is told to be gone. It is all beside that
// place, and the mouse goes through it. This app's camera leaves it out, as all of its small windows.
func outline(at image.Rectangle) (gone func()) {
	const through, bare = 0x80000 | 0x20, 0x80000000 // WS_EX_LAYERED | WS_EX_TRANSPARENT; WS_POPUP
	const all, asItIs, apart = 2, 4, 4               // LWA_ALPHA; SW_SHOWNOACTIVATE; RGN_DIFF
	var w uintptr
	application.InvokeAsync(func() {
		name := outlined()
		thick := int(2*call(user32, "GetDpiForSystem")+95) / 96
		b := at.Inset(-thick - 1)
		if w = call(user32, "CreateWindowExW", smallStyle|through, uintptr(unsafe.Pointer(name)), 0, bare,
			uintptr(b.Min.X), uintptr(b.Min.Y), uintptr(b.Dx()), uintptr(b.Dy()), 0, 0, call(kernel32, "GetModuleHandleW", 0), 0); w == 0 {
			return
		}
		ring := call(gdi32, "CreateRectRgn", 0, 0, uintptr(b.Dx()), uintptr(b.Dy()))
		within := call(gdi32, "CreateRectRgn", uintptr(thick), uintptr(thick), uintptr(b.Dx()-thick), uintptr(b.Dy()-thick))
		call(gdi32, "CombineRgn", ring, ring, within, apart)
		call(gdi32, "DeleteObject", within)
		call(user32, "SetWindowRgn", w, ring, 0) // which has it from now on
		call(user32, "SetLayeredWindowAttributes", w, 0, 255, all)
		call(user32, "ShowWindow", w, asItIs)
	})
	return func() {
		application.InvokeAsync(func() {
			if w != 0 {
				call(user32, "DestroyWindow", w)
				w = 0
			}
		})
	}
}
