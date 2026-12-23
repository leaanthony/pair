---
title: Tests
description: What the PAIR tests check, how to run them, their results, and what they do not cover.
order: 4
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
| `TestDiagonalMove` | Content that moves in two directions is found and copied |
| `TestIsolation` | Each image can be extracted when the block of every unrelated image is damaged |
| `TestOrder` | Images decode correctly in every order, even when the data for one of them is empty |
| `TestDepths` | The limit on ancestors is respected |
| `TestDamage` | A change to any byte is noticed, and so is a file cut short at any point |
| `TestHostile` | 5,000 files with altered headers do not crash or delay the decoder |
| `TestSIMD` | The assembly gives the same results as plain Go, for lengths 0 to 131 |
| `TestSpecification` | A second decoder, written from the specification, restores the same pixels |
| `TestSpecExample` | The worked example in the specification is correct |
| `TestDemoFiles` | The demo on this site uses the current decoder |
| `TestColourSpaceInFile` | Colour spaces are stored exactly, and damaged ones are refused. Conversion agrees with the decoder written from the specification |
| `TestICC` | Profiles survive being written and read, every kind of curve is right, and damaged profiles do not crash the reader |
| `TestMatchSpaces` | sRGB is chosen when no colour is lost, and the original profile when one is |
| `TestPNGSpace` | The colour information in PNG files is found |
| `TestColorSync` | Conversion is within 1 of the result from macOS. It runs only on a Mac |
| `TestPackProfiles` | `pack` and `unpack` handle profiles with each `-colour` setting |
| `TestUnpackErrorIsQuoted` | Names in a file cannot send control codes to the terminal through an error message |
| `FuzzDecode` | Altered files do not crash the decoder |
| `web/test.mjs` | The JavaScript decoder is exact, notices damage, and can fetch single images over HTTP |
| `web/gpu-test.html` | GPU drawing is exact |

Every image is decoded twice: once with the whole file, and once from a newly
opened file. The second pass checks that an image can be extracted alone.

### The specification check

`internal/speccheck` is a separate decoder. It follows the text of the
[specification](/specification/) and shares no code with the main package. It is
slow, but it shows that the page is complete and correct. It has the same author
as the main decoder, so a decoder by someone else would be a stronger check.

## Test images

| Set | Contents | Kind of file |
| --- | --- | --- |
| Dialog | 6 screenshots of an export window, in light and dark. One has a longer message that moves the table down by 18 pixels | Indexed |
| Photo | 1 page with a colourful gradient, in light and dark | Direct |
| Desktop | 10 dialogs with different messages, on a noisy background | Direct |
| Generated | Random images of many sizes, made by the tests | Both |

All the images are 1200 × 800 pixels, except the generated ones. The dialog and
photo sets are in `testdata`. The desktop set is not in the project. It was used
only to measure size.

## Results

These results are from 23 December 2026, on an Apple M4 Max with Go 1.26.2.

### Correctness

| Check | Result |
| --- | --- |
| Go with ARM64 assembly, AMD64 assembly, and no assembly | All tests pass |
| JavaScript decoder in Node.js | Exact |
| Go decoder as WebAssembly | Exact |
| GPU drawing in Chrome | Exact for opaque pixels. Transparent pixels are within rounding |
| Colour profiles in Chrome | Opaque pixels are the same as in a PNG with the same profile, on a Display P3 canvas |
| Fuzzing for 30 seconds | 9 million inputs, no crashes |

### Size

| Set | PNG | WebP, lossless | Animated WebP | PAIR |
| --- | ---: | ---: | ---: | ---: |
| Dialog, 12 images | 1,162,681 | 190,570 | 100,226 | **25,381** |
| Desktop, 10 images | 4,955,941 | 3,238,146 | 346,384 | **321,243** |
| Photo, 2 images | 353,270 | 177,478 | 105,916 | **93,204** |

Sizes are in bytes. The WebP files use the slowest and smallest lossless
settings. Animated WebP needs one file for each mode in the dialog set. The format
was tuned on the dialog and photo sets, and not on the desktop set.

### Data needed for one image

| Extract | Bytes needed |
| --- | ---: |
| Any one image from the dialog file, on average | 19,234 |
| The complete dialog file | 25,381 |

In this set, most of the data is in the shared root. Extracting one image saves
more when a file holds different kinds of pictures.

### Speed

| Task, with the dialog set | With assembly | Without assembly |
| --- | ---: | ---: |
| Pack 12 images | 334 ms | 344 ms |
| Decode the file | 22 ms | 22 ms |
| Decode the file and apply all colours | 28 ms | 30 ms |
| Extract one image | 19 ms | 19 ms |
| Decode the file in JavaScript (Node.js) | 42 ms | Not applicable |

Differences of a few percent are within the normal variation between runs.

## What is not covered

- **Real screenshots.** Every test image was generated. Real products can give
  different sizes.
- **Safari and Firefox.** Only Chrome has been tested.
- **Colours on a wide-gamut screen.** Only the pixel values were compared.
- **Large sets.** The largest set in these results has 12 images.
- **Old phones and slow computers.** Speed was measured on one fast computer.

## Test your own decoder

1. Write the sample files with the `WriteRaw` command above.
2. Decode `dialog.pair`, `photo.pair`, `alpha.pair`, `blank.pair`, `wide.pair`,
   and `custom.pair`. Together they use indexed and direct files, copies, patches,
   transparency, a patch with no data, and both kinds of colour space.
3. Compare each result with `<set>/<image>.<mode>.rgba`. These files hold the
   original pixels as RGBA bytes, numbered from 0.
4. Change one byte of a file, and check that your decoder reports an error.
