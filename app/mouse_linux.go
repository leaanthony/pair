package main

import "github.com/wailsapp/wails/v3/pkg/application"

// passMouse has nothing to do: a small window that is pressed has the keys.
func passMouse(*application.WebviewWindow, hand) (stop func()) { return func() {} }
