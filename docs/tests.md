---
slug: docs/tests
title: Tests
description: What the PAIR tests check, how to run them, their results, and what they do not cover.
order: 5
---

PAIR is lossless, so the main test is simple: every pixel that comes out must
equal the pixel that went in. The tests compare each decoder with the original
images, not with another decoder.

## Run the tests

Run these commands in the project folder:

@terminal{title="Go tests" language=bash prompt="$" comment="#"}
# Use the assembly for this computer.
$ go test ./...
# Use the AMD64 assembly. On an ARM Mac, this needs Rosetta.
$ GOARCH=amd64 go test ./...
# Use plain Go, without assembly.
$ go test -tags purego ./...
@end

Add `-v` to see file sizes and the structure of each file.

### Test the JavaScript decoder

The Go tests write sample files, with the original pixels beside them. The
JavaScript test then decodes the files. Node.js is necessary for this test only.

```sh
mkdir -p /tmp/pair
PAIR_RAW=/tmp/pair go test -count=1 -run WriteRaw .
node web/test.mjs /tmp/pair/dialog.pair /tmp/pair/dialog
node web/test.mjs /tmp/pair/photo.pair /tmp/pair/photo
node web/test.mjs /tmp/pair/alpha.pair /tmp/pair/alpha
node web/test.mjs /tmp/pair/blank.pair /tmp/pair/blank
node web/test.mjs /tmp/pair/wide.pair /tmp/pair/wide
node web/test.mjs /tmp/pair/custom.pair /tmp/pair/custom
node web/test.mjs /tmp/pair/film.pair /tmp/pair/film
```

Run the element and HTTP range tests with simulated browser APIs. To compare
WebAssembly output with the same original pixels, use the Go runtime script
from the toolchain that built the module.

```sh
node --test web/lifecycle.test.mjs
GOOS=js GOARCH=wasm go build -o /tmp/pair/pair.wasm ./cmd/pairwasm
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" /tmp/pair/wasm_exec.cjs
node web/test.mjs /tmp/pair/dialog.pair /tmp/pair/dialog /tmp/pair/pair.wasm /tmp/pair/wasm_exec.cjs
```

Test the Worker that serves byte ranges for the video and PAIR files on this site:

```sh
node --test worker/range.test.mjs
```

### Test drawing on the GPU

1. Start a local server that shares the `web` folder:

   ```sh
   go run ./internal/serve web
   ```

2. Open `http://127.0.0.1:8080/gpu-test.html?f=dialogs.pair` in a browser.

The page draws every image on the GPU, reads the pixels back, and compares them
with the CPU decoder. The result must show `gpu wrong 0` and `canvas wrong 0`.

To compare a file with PNG pictures that the browser draws itself, unpack the file
into a folder inside `web`, and add `&png=FOLDER` to the address.

### Fuzz the decoder

```sh
go test -run XXX -fuzz FuzzDecode -fuzztime 30s -fuzzminimizetime 1x .
```

`-fuzzminimizetime 1x` is important. Without it, Go spends most of the time
making its inputs smaller.

## What the tests check

| Test | What it checks |
| --- | --- |
| `TestFixtures` | The sample images are restored exactly, moved content is found, and the file does not grow past a set size |
| `TestShapes` | Tiny, narrow, and unequal sizes work, with 1 to 3 modes, transparency, and repeated images |
| `TestTooManyColours` | Images with too many colours for a table use a direct file |
| `TestVoteIndex` | Skipping uniform blocks and reusing an index gives the same matches as an exhaustive scan |
| `TestCandidateScheduling` | Serial and parallel encoding produce identical bytes |
| `TestSameFileEveryTime` | The number of cores, and which work finishes first, do not change the file |
| `TestSharedModels` | Images that continue from the same parent do not disturb each other, in any order |
| `TestCrowding` | A picture cannot be made to slow down the encoder's hash tables |
| `TestReadAhead` | Bytes read with the header are reused and checked, and returned pixels are independent |
| `TestLoadPixels` | The CLI preserves opaque and transparent pixels and their colour profile |
| `TestDiagonalMove` | Content that moves in two directions is found and copied |
| `TestIsolation` | Each image can be extracted when the block of every unrelated image is damaged |
| `TestOrder` | Images decode correctly in every order, even when the data for one of them is empty |
| `TestDepths` | The limit on ancestors is respected |
| `TestDamage` | A change to any byte is noticed, and so is a file cut short at any point |
| `TestHostile` | 5,000 files with altered headers do not crash or delay the decoder. Decoding images one by one and all at once gives the same result |
| `TestSIMD` | The assembly gives the same results as plain Go, for lengths 0 to 131 |
| `TestStills` | Files without a clip are the same, to the byte, as before the encoder knew about clips |
| `TestClips` | The rule for the names of clips. The JavaScript tests use the same cases, from `testdata/clips.json` |
| `TestClipNames` | Names made for a clip describe the same clip, and wrong times are refused |
| `TestEncodeClip`, `TestClipAnywhere`, `TestClipSizes` | Clips are restored exactly, with 1 to 3 modes, changing sizes, a table of colours or none, and images in any order beside others. A player needs few images at a time |
| `TestClipWork` | In a long clip, no image needs more work than a decoder allows |
| `TestClipEveryTime` | The number of cores does not change a clip |
| `TestClipMemory` | A long clip does not make the encoder keep more in memory |
| `TestProgress` | Progress goes from none to all without a step back, and can stop the encoder at any point |
| `TestLoadErrors`, `TestWalkErrors` | Errors from the caller's functions stop the work and are returned, and so is damage in a file |
| `TestChange` | An image can be made again from the one before and what changed |
| `TestSpecification` | A second decoder, written from the specification, restores the same pixels |
| `TestSpecExample` | The worked example in the specification is correct |
| `TestSpecClips` | So are its examples of clips |
| `TestExportClip` | The clip on the reference page shows the dialogs, and the page gives its size and names |
| `TestDemoFiles` | The demo on this site uses the current decoder |
| `TestDecoderTypes` | The TypeScript types name everything that the JavaScript decoder exports |
| `TestColourSpaceInFile` | Colour spaces are stored exactly, and damaged ones are refused. Conversion agrees with the decoder written from the specification |
| `TestICC` | Profiles survive being written and read, every kind of curve is right, and damaged profiles do not crash the reader |
| `TestMatchSpaces` | sRGB is chosen when no colour is lost, and the original profile when one is |
| `TestPNGSpace` | The colour information in PNG files is found |
| `TestColorSync` | Conversion is within 1 of the result from macOS. It runs only on a Mac |
| `TestPackClip`, `TestPackEvery` | `pack` makes clips from the names of files or with `-every`, puts the images in the order of time, and leaves out those that show nothing new. The output of `unpack` packs to the same file again |
| `TestUnpackClip` | `unpack` writes single images of a clip, and stops at damage |
| `TestDescribeClip` | `info` describes a clip in one line |
| `TestPackProfiles` | `pack` and `unpack` handle profiles with each `-colour` setting |
| `TestJS` | `js` writes the current decoder and its types, and replaces older copies |
| `TestUnpackDamaged` | `unpack` writes the images before a damaged one, and nothing after it |
| `TestUnpackSameName` | If two images have the same name, `unpack` keeps the first one and reports an error |
| `TestUnpackErrorIsQuoted` | Names in a file cannot send control codes to the terminal through an error message |
| `FuzzDecode` | Altered files do not crash the decoder, and pass the same checks as in `TestHostile` |
| `web/test.mjs` | JavaScript decodes exact pixels, notices damage and avoids duplicate range reads. The optional WASM check also tests handle cleanup |
| `web/lifecycle.test.mjs` | Elements share active files, release unused ones and handle interrupted requests. Lazy ones wait until they are near the screen, and free their pixels when they are not. Small images are smoothed. Clips show each image at its time, follow the visitor and scripts, keep their place when the theme changes, stop out of view, and keep few images |
| `web/gpu-test.html` | GPU drawing is exact |

Every image is decoded twice: once with the whole file, and once from a newly
opened file. The second pass checks that an image can be extracted alone.

### The specification check

`internal/speccheck` is a separate decoder. It follows the text of the
[specification](/docs/specification/) and shares no code with the main package. It is
slow, but it shows that the page is complete and correct. It has the same author
as the main decoder, so a decoder by someone else would be a stronger check.

## Test images

| Set | Contents | Kind of file |
| --- | --- | --- |
| Dialog | 6 screenshots of an export window, in light and dark. One has a longer message that moves the table down by 18 pixels | Indexed |
| Photo | 1 page with a colourful gradient, in light and dark | Direct |
| Desktop | 10 dialogs with different messages, on a noisy background | Direct |
| Mac | 4 real screenshots of a window in macOS 27, in light and dark, at 1040 × 664 pixels. macOS tagged them as Display P3 | Indexed |
| Clips | 6 clips of an interface, each with 100 images in light and dark | Indexed |
| Generated | Random images of many sizes, made by the tests | Both |

The dialog, photo, desktop, and clip images are 1200 × 800 pixels. The dialog and photo
sets are in `testdata`. The desktop, Mac, and clip sets are not in the project.

## Results

These results are from 23 December 2026, on an Apple M4 Max with Go 1.26.2. The
speed and every correctness check were measured again on 24 December, after the
encoder and decoder became faster.

### Correctness

| Check | Result |
| --- | --- |
| Go with ARM64 assembly, AMD64 assembly, and no assembly | All tests pass |
| JavaScript decoder in Node.js | Exact |
| Go decoder as WebAssembly | Exact |
| GPU drawing in Chrome, Safari, and Firefox | Exact for opaque pixels. Transparent pixels are within rounding |
| Colour profiles | See [Browsers](#browsers) |
| Fuzzing for 30 seconds | 3 million inputs, no crashes |

### Browsers

Each browser drew profiled files, and its canvas was compared with the original PNG
files drawn by the same browser. The files were the Mac set, and the dialog, photo,
and generated sets with a profile added. Only opaque pixels were compared.

| Browser | Canvas used | Profiled files drawn on | Largest difference from the PNG |
| --- | --- | --- | ---: |
| Chrome 159 | Display P3 | GPU | 0 |
| Safari 27.0.1 | Display P3 | CPU | 0 |
| Firefox 162.0.2 | sRGB | GPU | 1 of 255 |

Safari changes some Display P3 values by up to 2 when it copies a picture from the
GPU. `pair.js` tests for this once, and then uses the CPU for files that have a
profile. Files without a profile use the GPU in all three browsers. Firefox has no
Display P3 canvas, so it shows these files in sRGB.

Two pictures from the Mac set were also compared on a wide-gamut screen, beside
their PNG files, with a capture of the browser window. In Safari every pixel was the
same. In Firefox, 311 of 1,381,120 pixels differed, all by 1.

### Size

| Set | PNG | WebP, lossless | Animated WebP | PAIR |
| --- | ---: | ---: | ---: | ---: |
| Dialog, 12 images | 1,162,681 | 190,570 | 100,226 | **25,381** |
| Desktop, 10 images | 4,955,941 | 3,238,146 | 346,384 | **321,243** |
| Mac, 8 images | 496,246 | 122,972 | 105,600 | **41,969** |
| Photo, 2 images | 353,270 | 177,478 | 105,916 | **93,204** |

Sizes are in bytes. The WebP files use the slowest and smallest lossless
settings. Animated WebP needs one file for each mode in the dialog and Mac sets. The
format was tuned on the dialog and photo sets, and not on the desktop or Mac sets.

### Clips

These results are from 29 December 2026. Every clip has 100 images in two modes. PAIR has
both modes in one file, and the others need two files. Sizes are in kilobytes.

| Clip | WebP, lossless | AV1 video, lossy | PAIR |
| --- | ---: | ---: | ---: |
| Pointer and click in a dialog | 138.6 | 79.6 | **40.0** |
| Pointer and click in a window | 409.5 | 149.7 | **80.4** |
| Typing in a terminal | 42.9 | 44.9 | **14.0** |
| Progress bar | 189.6 | 80.1 | **30.8** |
| Scrolling through a list | 9,631.0 | 446.1 | **171.0** |
| A menu that fades in and out | 769.1 | **155.9** | 477.9 |

The WebP files use the slowest and smallest lossless settings. The videos use SVT-AV1 at a
high quality, `crf 20`. The menu shows the limit of clips: a fade changes many pixels in
every image, and a video of it is smaller.

These clips take 0.2 to 1.4 seconds to pack. In Node.js, most images after the first are
decoded in less than 0.5 ms, and the slowest one in 10 ms. At 60 images a second, there
are 16.7 ms for each. A clip of 990 images in two modes, at 2400 × 1600 pixels, takes 11
seconds to pack and about 1 GB of memory.

In Chrome and in WebKit, the engine of Safari, the clips play at the right speed and every
image that was compared is exact. All released decoders, from v1.0.0 to v1.3.1, restore
every image of these clips exactly, in Go and in JavaScript.

### Data needed for one image

| Extract | Bytes needed |
| --- | ---: |
| Any one image from the dialog file, on average | 19,234 |
| The complete dialog file | 25,381 |

In this set, most of the data is in the shared root. Extracting one image saves
more when a file holds different kinds of pictures.

### Speed

The computer has 14 cores.

| Task, with the dialog set | All cores | All cores, without assembly | One core |
| --- | ---: | ---: | ---: |
| Pack 12 images | 41 ms | 51 ms | 46 ms |
| Decode the file | 9 ms | 9 ms | 11 ms |
| Decode the file and apply all colours | 11 ms | 16 ms | 13 ms |
| Extract one image | 9 ms | 10 ms | 9 ms |

Every image in this set depends on the first one, so more cores help only a little.
They help more if a file has several images that do not depend on each other. For
example, `static/home/how.pair` decodes in 34 ms on all cores, and in 85 ms on one.

JavaScript uses one core. In Node.js, it decodes the dialog file in 44 ms the first
time, and in 25 ms after several times. Chrome, Safari, and Firefox need 41 to 44 ms
to decode the file and apply all colours the first time.

Differences of a few percent are within the normal variation between runs. To
measure your own computer, run `go test -run '^$' -bench . -benchmem .` in the
project folder. Set `GOMAXPROCS=1` to use one core.

## What is not covered

- **Screenshots of finished products.** The Mac set shows a small window made for
  this test. Real products can give different sizes.
- **Browsers on other systems.** Chrome, Safari, and Firefox were tested only on a
  Mac. Phones and tablets were not tested.
- **Clips in Firefox.** Clips were played in Chrome, and in WebKit, the engine of Safari.
- **Clips of real applications.** The clips were made for these tests. Real interfaces
  often fade, and clips of them are then larger.
- **Large sets.** Apart from the clips, the largest set in these results has 12 images.
- **Old phones and slow computers.** Speed was measured on one fast computer, with
  an ARM processor.

## Test your own decoder

1. Write the sample files with the `WriteRaw` command above.
2. Decode `dialog.pair`, `photo.pair`, `alpha.pair`, `blank.pair`, `wide.pair`,
   `custom.pair`, and `film.pair`. Together they use indexed and direct files, copies,
   patches, transparency, a patch with no data, both kinds of colour space, and a clip.
3. Compare each result with `<set>/<image>.<mode>.rgba`. These files hold the
   original pixels as RGBA bytes, numbered from 0.
4. Change one byte of a file, and check that your decoder reports an error.
5. If your decoder plays clips, check it with `testdata/clips.json`. That file has names
   of images, and the clips that they make.
