package main

import "image"

func cannotPress() string { return "the virtual screen has nothing that gives a window the keys" }

func hover(image.Point) {}

func button(image.Point, bool) {}

var theHotkey, theEscape int

func press(int) {}

func scale() float64 { return 1 }

func windowsOf(uint32) []realWindow { return nil }

func troubles(uint32, string) (later func()) { return func() {} }
