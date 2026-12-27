---
slug: docs/reference-implementation
title: Reference implementation
description: Pack PAIR files, and read them from Go, JavaScript, or WebAssembly.
order: 4
---

The reference implementation has an encoder and decoder in Go, and a decoder in
JavaScript for web pages. It has no dependencies outside the Go standard library.

| Part | Location | Purpose |
| --- | --- | --- |
| Go package | The project root | Encodes and decodes |
| Command-line tool | `cmd/pair` | Packs and unpacks PNG files |
| JavaScript decoder | `web/pair.js` | Shows images on a web page |
| WebAssembly decoder | `cmd/pairwasm` | The Go decoder, for comparison |

## Pack your first file

To pack and edit files in a window, use [PAIR Studio](/studio/), the desktop app. To do it
in a terminal, follow these steps.

Go 1.26 or later is necessary. Run these commands in a copy of
[the repository](https://github.com/leaanthony/pair). Or [download the `pair` command](/docs/downloads/)
and skip the first step.

@steps
### Build the tool

```sh
go build -o pair ./cmd/pair
```

### Name your screenshots

Use the pattern `NAME.MODE.png`, for example `login.light.png` and
`login.dark.png`. All modes of an image must have the same size.

### Pack them

```sh
./pair pack -o dialogs.pair screenshots/*.png
```

The tool decodes the result and compares every pixel before it writes the file.

### Look inside

```sh
./pair info dialogs.pair
```

This command shows the parent of each image, and how many bytes it needs if you
extract it alone.
@end

## Command line

| Command | Result |
| --- | --- |
| `pair pack -o FILE IMAGES...` | Packs PNG files |
| `pair unpack [-d FOLDER] FILE` | Writes every image as a PNG file |
| `pair unpack -image NAME FILE` | Writes one image, in every mode |
| `pair info FILE` | Shows the structure of a file |
| `pair js [-d FOLDER]` | Writes the JavaScript decoder and its TypeScript types |

`pack` has these options:

| Option | Default | Meaning |
| --- | --- | --- |
| `-modes` | `light,dark` | The mode names to look for in file names |
| `-depth` | `4` | The most ancestors that an image can need. `0` makes every image independent |
| `-colour` | `auto` | What to do with colour profiles: `auto`, `srgb`, or `keep`. See below |

If no file name contains a mode, each file becomes an image with one mode called
`default`. `unpack` does not replace existing files.

`pack` refuses 16-bit PNG files because it would lose detail.

### Colour profiles

Screenshots from a Mac usually contain a colour profile. `pack` deals with it for
you, and prints what it did:

1. It converts the images to sRGB.
2. If no colour is lost, it stores the sRGB images.
3. If a colour is lost, it stores the original values and their profile instead. A
   colour is lost if it is outside sRGB, or if it becomes the same as another one.

Display P3 adds 1 byte to the file. Other profiles add about 550 bytes, or about
1,600 bytes if each channel has its own curve.

| `-colour` | Result |
| --- | --- |
| `auto` | The steps above |
| `srgb` | Always converts to sRGB, even if colours are lost |
| `keep` | Always stores the original values and their profile |

A file has only one colour space. If the images have different profiles and do not
all fit in sRGB, `pack` converts them all to Display P3.

`pack` reads RGB profiles that have a matrix and curves, which is what screens use.
It shows a warning for any other kind, such as CMYK or HDR, and treats the image as
sRGB. `unpack` writes a profile into each PNG file if the images are not sRGB.

## Use it on a web page

The `pair` command contains the JavaScript decoder. Write it to your site's folder:

```sh
./pair js -d public
```

This writes `pair.min.js`, and `pair.min.d.ts` with its TypeScript types. It replaces
older copies, so run it again when you update `pair`. If you do not have the command,
[download `pair.min.js`](https://github.com/leaanthony/pair/releases/latest/download/pair.min.js)
(22.4&nbsp;KB).

Copy your `.pair` file to the same folder. Then add:

```html
<script type="module" src="/pair.min.js"></script>

<pair-image src="/dialogs.pair" name="login" alt="Sign-in dialog"></pair-image>
```

| Attribute | Meaning |
| --- | --- |
| `src` | The address of the PAIR file |
| `name` | The image name. Without it, the first image is shown, and the whole file is fetched |
| `mode` | The mode name. Without it, the image follows the visitor's light or dark setting |
| `alt` | A description of the image |
| `loading` | `lazy` waits until the image is less than a screen away. Without it, the image loads at once |

If your site has its own light and dark switch, set `mode` from that switch.

The element fires `load` when an image is drawn, and `error` if it cannot be. Its
content is shown until the first image is ready, so you can put a fallback inside.
A browser can download a fallback `<img>` even when it is replaced.

### Pages with many images

Add `loading="lazy"` to the images further down the page:

```html
<pair-image src="/dialogs.pair" name="export" alt="Export dialog"
  loading="lazy"></pair-image>
```

The element fetches a lazy image when it is less than a screen away. When the image is
further away again, the element frees its pixels and keeps the compressed file. A long
page then needs memory mainly for the images near the screen. When the visitor comes
back, the element draws the image again without a request.

Give lazy images a size in your CSS, for example with `aspect-ratio`. Without one, the
page moves when an image arrives. If a visitor prints the page, lazy images that never
came near the screen are missing.

### Fetch only what is needed

If an element has a `name`, the decoder requests the first 4,096 bytes. It keeps any
image data that arrives with the header, even if the response ends partway through a
block. It then requests the missing bytes for the selected image and its dependencies.
If the server ignores HTTP ranges, the decoder uses the full response.

If an element has no `name`, the decoder requests the whole file at once. This is
faster for a file with one image. For a file with several images, always give a
`name`.

Elements with the same URL share a file. When the last element using a URL
leaves the page or changes its source, the decoder releases the file and its
GPU textures. Returning to the URL opens it again.

### JavaScript API

```js
import { openPair, drawPair } from '/pair.min.js';

const file = await openPair('/dialogs.pair');
await file.load('login', 'dark');
drawPair(file, document.querySelector('canvas'), 'login', 'dark');
```

| Function | Purpose |
| --- | --- |
| `openPair(url)` | Opens a file and fetches its header. Add `{ firstBytes: Infinity }` to fetch the whole file |
| `decodePair(bytes)` | Opens a file that is already in memory. `load` is not necessary |
| `file.images`, `file.modes` | The names in the file |
| `file.size(image)` | The width and height, without loading the image |
| `file.load(image, mode)` | Fetches the blocks for one image |
| `file.rgba(image, mode, space)` | Returns RGBA bytes, in sRGB unless you give a space |
| `drawPair(file, canvas, image, mode, shown)` | Draws an image. Returns `'gpu'` or `'cpu'` |
| `file.release()` | Frees decoded pixels and shared GPU textures, keeping compressed blocks |

You can give images and modes by name or by number. Decoding runs on the main
thread.

Browsers skip pixels when they show a canvas at less than half its size, so small text
gets gaps. To prevent this, give `drawPair` the width of the canvas on the screen, in
screen pixels, as `shown`. `<pair-image>` does this itself.

If a file has a colour space, `drawPair` and `<pair-image>` show it in Display P3
where the browser can, and in sRGB elsewhere. Safari draws these files on the CPU,
because its GPU route is not exact for them. `rgba` returns sRGB values. Give it a
third argument of `'display-p3'` for that space, or `'original'` for the stored values.

## Use it from Go

Add the module to your project:

```sh
go get github.com/leaanthony/pair
```

Then import it as `github.com/leaanthony/pair`. To pin a release, append the
version to the module path in the command above, for example
`go get github.com/leaanthony/pair@v1.3.0`.

```go
in, err := os.Open("dialogs.pair")
if err != nil {
	return err
}
defer in.Close()

file, err := pair.Open(in) // reads the header and keeps any data that came with it
if err != nil {
	return err
}
i := file.Find("login") // -1 if there is no such image
if i < 0 {
	return errors.New("no image called login")
}
w, h := file.Size(i)
pixels, err := file.RGBA(i, 0) // reads and decodes only what this image needs
```

| Function | Purpose |
| --- | --- |
| `Encode(modes, images)` | Packs images into a file |
| `EncodeDepth(modes, images, depth)` | The same, with a limit on ancestors |
| `EncodeSpace(space, modes, images, depth)` | The same, for pixels that are not sRGB |
| `PNGSpace(png)` | Finds the colour space of a PNG file |
| `ParseICC(profile)` | Reads a colour profile |
| `MatchSpaces(images, spaces, policy)` | Chooses one space for a set of images, as `pack` does |
| `Open(reader)` | Opens a file from any `io.ReaderAt` |
| `OpenLimit(reader, maxPixels)` | The same, with your own limit on image size |
| `Decode(bytes)` | Opens a file in memory and checks every image, using several cores |
| `file.RGBA(image, mode)` | Returns one image as RGBA bytes, in the space `file.Space` |
| `file.Space.ToSRGB(pixels)` | Converts those bytes to sRGB. It does nothing if they are sRGB already |
| `file.Info()` | Describes the structure without decoding |
| `file.Release()` | Frees decoded images |

Decoded images stay in memory until you call `Release`.

`Decode` works on several images at the same time, on as many cores as Go's
`GOMAXPROCS` limit allows. A file from `Open` decodes one image at a time, when you
ask for it. Both are safe for use from several goroutines.

## How the encoder works

The specification does not say how to encode. This encoder does the following for
each image:

1. **It chooses a parent.** It compares the image with up to 48 earlier ones and
   takes the one with the fewest different pixels. It prefers images near a root
   when the difference is small.
2. **It looks for moved content.** Small textured blocks that occur once in the
   parent vote for the distance that they moved. The best distances are tested,
   and each useful move becomes a Copy.
3. **It covers what is wrong.** It draws a few rectangles around the remaining
   pixels and makes each one a Patch.
4. **It compares the results.** It encodes the image with and without copies and
   keeps the smaller result. It also tries a root for an image that is very
   different, and prefers the root if it costs at most 5% more.

An indexed file is best for user interfaces. With more than 2,048 colours, the
encoder also tries a direct file and keeps the smaller one.

When several searches use the same parent, the encoder reuses its index of
textured blocks. Only the most recent index stays in the cache.

The encoder can use several cores. It tries different ways to encode one image at
the same time, and also an indexed and a direct file if it must compare them. It
stops a try that is already too large to win. It checks the CPU count and Go's
current `GOMAXPROCS` limit at runtime. If either is one, it does all the work in the
calling goroutine. The encoded bytes are the same at every worker count.

## What runs where

| Work | Where it runs |
| --- | --- |
| Decoding patches | CPU. Each pixel depends on the one before it, so one image cannot be split up. In Go, `Decode` works on images that do not depend on each other at the same time |
| Applying colours in a browser | GPU, with WebGL2. The CPU is used if WebGL2 is not available, or if the GPU route is not exact for a file with a colour profile |
| Applying colours in Go, and comparing images during encoding | Assembly on ARM64 and AMD64. Other systems use plain Go |

In Go, the decoder writes indexed colours straight into the RGBA buffer it
returns. Each call gives you a separate buffer that you can change safely.

In an indexed file, a change between light and dark only selects another colour
table, so nothing is decoded again.

The build tag `purego` turns the assembly off, and the package then does not use
`unsafe`.

## WebAssembly

The Go decoder also compiles to WebAssembly:

```sh
GOOS=js GOARCH=wasm go build -ldflags="-s -w" -o pair.wasm ./cmd/pairwasm
```

Once the Go runtime has started, pass a `Uint8Array` to `pairDecode`. Close the
handle as soon as you finish with it so Go can reclaim the decoded file.

```js
const file = pairDecode(bytes);
if (file instanceof Error) throw file;
try {
  const pixels = file.rgba(0, 0);
  if (pixels instanceof Error) throw pixels;
  // The returned pixels remain usable after close().
} finally {
  file.close();
}
```

Calling `close()` twice is safe. After closing, `size()` and `rgba()` return an
`Error`. Where available, `FinalizationRegistry` provides a fallback for
discarded handles, but its timing is unpredictable. For web pages, use
`pair.js` for HTTP range requests and GPU drawing.

## Source files

@filetree
format.go  Header reading, writing, and checks
model.go  The entropy coder and pixel model
decode.go  Opens files and extracts images
encode.go  Chooses parents, copies, and patches
colour.go  Colour profiles and conversion
plane.go  Pixel storage and copying
simd_arm64.s  ARM64 assembly
simd_amd64.s  AMD64 assembly
cmd/
  pair/  Command-line tool
  pairwasm/  WebAssembly decoder
web/
  pair.js  JavaScript decoder and GPU drawing
  pair.min.js  the same decoder, minified by scripts/minify.sh
  pair.min.d.ts  its TypeScript types
  web.go  Embeds the decoder in the command-line tool
internal/
  speccheck/  A decoder written from the specification, for tests
docs/  This documentation
@end
