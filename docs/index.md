---
title: PAIR
description: An image format that stores many similar screenshots, in light and dark mode, in one small lossless file.
order: 1
---

<img class="pair-logo" src="/brand/pair.svg" width="160" height="160" alt="PAIR logo: sunlit mountains reflected above a crescent moon">

PAIR is an image format for sets of similar pictures. It stores many
screenshots, each in light and dark mode, in one lossless file. Any single
picture can be extracted without decoding the rest.

@note{type=important title="Draft format"}
PAIR is version 1 and is not final. Files made today may not open after the
format changes, so keep your original images.
@end

## See it work

This picture comes from one 25 KB file that holds six screenshots in two modes.
Choose a screenshot, or change this site between light and dark.

<div class="pair-demo">
<fieldset>
<legend>Screenshot</legend>
<label><input type="radio" name="shot" value="0" checked> Original</label>
<label><input type="radio" name="shot" value="1"> Finished</label>
<label><input type="radio" name="shot" value="2"> Server error</label>
<label><input type="radio" name="shot" value="3"> Selected row</label>
<label><input type="radio" name="shot" value="4"> Exporting</label>
<label><input type="radio" name="shot" value="5"> Longer message</label>
</fieldset>
<pair-image src="/demo/dialogs.pair" name="0" alt="A file export dialog with a list of nine reports">This demo needs JavaScript.</pair-image>
<output></output>
</div>
<script type="module" src="/demo/demo.js"></script>

## Why it exists

Documentation often shows the same window many times. One screenshot shows a
message, the next shows an error, and the next shows a selected row. Nearly every
pixel is the same.

Common image formats cannot use that. A PNG or WebP file knows nothing about the
file next to it, so a website sends the same window again for every screenshot.
Dark mode doubles the cost, although only the colours differ.

PAIR removes three kinds of repetition:

- **Between screenshots.** Only the pixels that changed are stored.
- **Between light and dark.** The picture is stored once, with a colour table for
  each mode.
- **When content moves.** If a longer message pushes a table down, the table is
  copied to its new place, not stored again.

## How much it saves

All of these results are lossless. Sizes are in kilobytes (1 KB = 1,000 bytes).

| Method | Dialog: 6 screenshots, 2 modes | Desktop: 10 screenshots, 1 mode | Mac: 4 screenshots, 2 modes |
| --- | ---: | ---: | ---: |
| Separate PNG files | 1,162.7 KB | 4,955.9 KB | 496.2 KB |
| Separate WebP files | 190.6 KB | 3,238.1 KB | 123.0 KB |
| Animated WebP | 100.2 KB (2 files) | 346.4 KB | 105.6 KB (2 files) |
| **PAIR** | **25.4 KB** | **321.2 KB** | **42.0 KB** |

The format was tuned on the dialog set but not on the other two, so they are the
fairer tests. The dialog and desktop sets are generated pages. The Mac set is real
screenshots of a small macOS window made for the test. See [Tests](/tests/) for the method.

## How it works

1. The encoder gives a number to each combination of light and dark colour. The
   picture becomes a grid of numbers with one colour table per mode.
2. The encoder arranges the pictures in a tree. Each picture can build on one
   earlier picture, called its parent.
3. Each picture stores a short list of operations: start from the parent, copy an
   area that moved, and patch the pixels that are still wrong.
4. A purpose-built coder compresses the patches. It also inherits what it learned
   from the parent.

```d2 title="A tree of screenshots. The original is the root. Four screenshots build on it, and the server error screenshot builds on the finished screenshot."
direction: right
Original (root) -> Finished -> Server error
Original (root) -> Selected row
Original (root) -> Exporting
Original (root) -> Longer message
```

To show **Longer message**, a decoder reads the root and that one picture. It does
not read the other four.

## When to use it

PAIR suits:

- documentation with many screenshots of the same windows
- pages that offer both light and dark screenshots
- screenshots that must stay sharp and exact

Use another format when:

- **You have photographs.** A lossy format such as AVIF or WebP is far smaller.
- **Your pictures are not alike.** There is little to share between them.
- **A page shows one picture in one mode.** A single WebP file is simpler and
  about as small.
- **The picture must work without JavaScript.** No browser reads PAIR itself. The
  decoder adds 9.8 KB (Brotli) to the page.

## Why not an existing format?

Animated WebP and image sequences in AVIF also store changes between pictures.
They are made for playback, so they have no names and no quick way to reach one
picture by itself. They also have no link between two pictures that differ only in
colour: in dark mode every pixel has changed.

## The name

PAIR stands for **P**atched **A**nd **I**ndexed **R**asters.

*Pair* is also Welsh for cauldron. In the Second Branch of the Mabinogi, the
[Pair Dadeni](https://en.wikipedia.org/wiki/Pair_Dadeni), the Cauldron of
Rebirth, brings the dead back to life. This format brings whole pictures back
from fragments. In English, the word describes the light and dark pairs that it
stores.

## Next steps

@cards{cols=3}
[Specification](/specification/)
The exact file layout and decoding rules.

---

[Reference implementation](/reference-implementation/)
Pack files, and use them from Go or a web page.

---

[Tests](/tests/)
What is checked, how to run it, and what is not covered.
@end
