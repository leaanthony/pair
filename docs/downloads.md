---
slug: docs/downloads
title: Downloads
description: The files of the latest PAIR release, and how large they are.
order: 2
---

The latest release is **v1.3.1**, from 28 December 2026.
[See what is new](https://github.com/leaanthony/pair/releases/tag/v1.3.1).

A Mac with Apple silicon has an ARM processor. 1&nbsp;MB is 1,000&nbsp;KB, and 1&nbsp;KB is 1,000 bytes.

## PAIR Studio

[The desktop app](/studio/) makes and edits PAIR files. The files for macOS are signed, and
Apple has checked them. The app for Windows is not signed, so Windows warns you the first
time. [This is what to press then](/studio/#download).

| System | Intel or AMD | ARM |
| --- | --- | --- |
| macOS 13 or later |  | [`.dmg`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-studio-darwin-arm64.dmg) 13.0&nbsp;MB |
| Windows 10 or later | [`.exe`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-studio-windows-amd64.exe) 18.1&nbsp;MB | [`.exe`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-studio-windows-arm64.exe) 16.5&nbsp;MB |
| Debian 13, Ubuntu 24.04, or later | [`.deb`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-studio-linux-amd64.deb) 13.6&nbsp;MB | [`.deb`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-studio-linux-arm64.deb) 12.5&nbsp;MB |
| Fedora | [`.rpm`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-studio-linux-amd64.rpm) 14.0&nbsp;MB | [`.rpm`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-studio-linux-arm64.rpm) 12.9&nbsp;MB |
| Another Linux, with glibc 2.39 or later | [`.AppImage`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-studio-linux-amd64.AppImage) 106.1&nbsp;MB | [`.AppImage`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-studio-linux-arm64.AppImage) 107.1&nbsp;MB |

The app updates itself with a file that holds only the app:
[macOS](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-studio-darwin-arm64.zip) 12.6&nbsp;MB,
[Windows](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-studio-windows-amd64.zip) 13.8&nbsp;MB,
[Windows on ARM](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-studio-windows-arm64.zip) 12.4&nbsp;MB.
On Linux, it takes the `.AppImage`. A `.deb` or `.rpm` does not update itself.

## The `pair` command

The files for macOS are signed and checked by Apple too.

| System | Intel or AMD | ARM |
| --- | --- | --- |
| macOS | [`.tar.gz`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-darwin-amd64.tar.gz) 1.1&nbsp;MB | [`.tar.gz`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-darwin-arm64.tar.gz) 973.6&nbsp;KB |
| Windows | [`.zip`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-windows-amd64.zip) 1.1&nbsp;MB | [`.zip`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-windows-arm64.zip) 984.0&nbsp;KB |
| Linux | [`.tar.gz`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-linux-amd64.tar.gz) 1.0&nbsp;MB | [`.tar.gz`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-linux-arm64.tar.gz) 948.5&nbsp;KB |

With Go 1.26 or later, you can also install it like this:

```sh
go install github.com/leaanthony/pair/cmd/pair@v1.3.1
```

## For a web page

The `pair` command contains the first two of these: [`pair js`](/docs/reference-implementation/#use-it-on-a-web-page)
writes them to your site.

| File | What it is | Size |
| --- | --- | ---: |
| [`pair.min.js`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair.min.js) | The decoder. Compressed, a browser fetches less than half of this | 22.4&nbsp;KB |
| [`pair.min.d.ts`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair.min.d.ts) | Its types, for TypeScript | 2.4&nbsp;KB |
| [`pair.js`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair.js) | The same decoder with its comments, to read | 42.2&nbsp;KB |
| [`dialogs.pair`](https://github.com/leaanthony/pair/releases/download/v1.3.1/dialogs.pair) | An example: six images in light and dark mode | 25.4&nbsp;KB |
| [`pair-wasm.zip`](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-wasm.zip) | The Go decoder in WebAssembly, for comparison | 731.1&nbsp;KB |

## Check a download

The release has a list of checksums for [the app](https://github.com/leaanthony/pair/releases/download/v1.3.1/pair-studio-SHA256SUMS)
and one for [everything else](https://github.com/leaanthony/pair/releases/download/v1.3.1/SHA256SUMS).
