// Package web holds the JavaScript decoder, which shows PAIR files on a web page.
package web

import "embed"

// Files holds pair.min.js and pair.min.d.ts, its TypeScript types.
//
//go:embed pair.min.js pair.min.d.ts
var Files embed.FS
