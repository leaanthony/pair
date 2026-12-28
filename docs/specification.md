---
slug: docs/specification
title: Specification
description: The PAIR version 1 file layout, operations, and entropy coding.
order: 3
---

This page defines version 1 of the PAIR format. It contains everything needed to
write a decoder.

@note{title="Version 1 is final"}
Every decoder for version 1 must read every valid version 1 file. Any change to
the format gets a new version number.
@end

## Concepts

A PAIR file holds one or more **images**. Each image has one or more **modes**,
such as light and dark. Pixels are 8-bit RGBA with straight alpha, and are
restored exactly. The file extension is `.pair`.

There are two kinds of file:

- An **indexed** file gives a number to each distinct combination of colours
  across the modes. It stores each image once, as a grid of these numbers, with
  one colour table per mode.
- A **direct** file stores RGBA values. It suits photographic content.

The unit of storage is a **frame**:

- An indexed file has one frame per image.
- A direct file has `images × modes` frames, ordered by image and then by mode.

Frames form trees. A frame can name one earlier frame as its **parent**. It then
inherits the parent's pixels and the state of the parent's coder. A frame without
a parent is a **root**. To decode a frame, a decoder needs only that frame and its
ancestors.

## Notation

| Term | Meaning |
| --- | --- |
| `uv` | An unsigned LEB128 number of at most 5 bytes: 7 bits per byte, lowest bits first, with the top bit set on every byte except the last |
| `sv` | A signed number stored as a `uv`: `2n` when `n ≥ 0`, and `-2n - 1` when `n < 0` |
| `crc` | A CRC-32 (IEEE) in 4 bytes, little-endian |
| `>>` | Shift right, rounding down |
| `mul(a, b)` | The low 32 bits of `a × b`, unsigned |
| `[x]` | 1 if `x` is true, otherwise 0 |

All arithmetic uses whole numbers, except in [Showing colours](#showing-colours). The words *must* and *should* state
requirements and recommendations.

## File layout

```text
+--------+--------------------+---------------+---------------+-----
| Header | Colour table block | Frame 0 block | Frame 1 block | ...
+--------+--------------------+---------------+---------------+-----
```

A direct file has no colour table block.

The **header** describes the whole file. The **blocks** hold the coded pixels.
Blocks follow the header with no gaps, so the sizes in the header give the
position of every block. A reader can fetch the header first, and then only the
blocks that it needs.

### Header

| Field | Type |
| --- | --- |
| The letters `PAIR` | 4 bytes |
| Version: `1` | 1 byte |
| Number of header bytes after this field, including the final checksum | `uv` |
| Flags: bit 0 is set for a direct file, bit 1 is set if there is a colour space, and all other bits must be 0 | 1 byte |
| Only if flag bit 1 is set: colour space | See [Colour space](#colour-space) |
| Number of modes, 1 to 16 | `uv` |
| Number of images, 1 to 16,384 | `uv` |
| Mode names, then image names | For each: length in bytes (`uv`), then UTF-8 text |
| Indexed files only: number of colours, 1 to 65,536 | `uv` |
| Indexed files only: size of the colour table block | `uv` |
| Indexed files only: checksum of the colour table block | `crc` |
| One record for each frame | See below |
| Checksum of all earlier bytes in the file | `crc` |

A name must be at most 4,096 bytes. Mode names should be unique, and so should
image names. If a name is repeated, a search by name finds the first.

### Colour space

The colour space says what the RGB values mean. There is one for the whole file. A
file without this field is sRGB. It starts with a one-byte kind:

| Kind | Meaning | Fields that follow |
| ---: | --- | --- |
| 1 | Display P3 | None |
| 2 | Custom | Number of curves, 1 or 3 (1 byte). Then a matrix of 9 numbers, each a signed 32-bit integer. Then 256 unsigned 16-bit integers for each curve |

All of these integers are little-endian. A decoder must reject any other kind or
number of curves. See [Showing colours](#showing-colours) for their use.

### Frame record

| Field | Type |
| --- | --- |
| Distance back to the parent, or 0 for a root. Frame 5 with the value 2 has frame 3 as its parent | `uv` |
| Operations, ending with End | See below |
| Size of this frame's block | `uv` |
| Checksum of this frame's block, present only if its size is not 0 | `crc` |

## Operations

Each operation is a one-byte code followed by its fields.

| Code | Name | Fields | Effect |
| ---: | --- | --- | --- |
| 0 | End | None | Finishes the frame |
| 1 | Copy | `sx`, `sy` (`uv`), `dx`, `dy` (`sv`), `w`, `h` (`uv`) | Copies the `w × h` area at (`sx`, `sy`) in the parent to (`sx + dx`, `sy + dy`) in this frame |
| 2 | Patch | `x`, `y`, `w`, `h` (`uv`) | Decodes the `w × h` area at (`x`, `y`) from this frame's block |
| 3 | Base | None | Copies the area that this frame and its parent share, measured from the top-left corner |
| 4 | Size | `w`, `h` (`uv`) | Sets the size of this frame |

These rules apply:

1. A new frame starts with every value 0. Operations run in order.
2. Size must be the first operation if it is present. Without it, a frame has the
   size of the frame before it in the file, which is not always its parent. Frame 0
   must have a Size.
3. Base must come before every Copy and Patch, and can occur once.
4. Base and Copy must not occur in a root.
5. Every area must be at least 1 × 1 and must lie inside its frame.
6. Coordinates, sizes, and shifts must not exceed 65,536.
7. In a direct file, all modes of an image must have the same size.
8. A decoder must reject an operation code that it does not know. Ignoring one
   would give a wrong picture without a warning.

### Moved content and edges

When content moves, a Copy leaves some pixels uncovered, and other pixels fall
outside the frame. Neither case needs a special rule. The encoder clips the area
to the frame and covers every wrong pixel with a Patch.

A Copy always reads from the parent, which is complete, so source and target
cannot interfere.

### Adding operations

Codes from 5 are reserved. A new operation needs a new version number.

## Range decoder

Each block is a separate stream of binary decisions. The decoder has two unsigned
32-bit values. It starts with `range = 0xFFFFFFFF`, and with `code` set to the
first 4 bytes of the block, highest byte first.

Reading past the end of the block gives 0. Encoders should drop zeros from the end
of a block.

To decode a bit that has a probability of `q / 32768` of being 1:

```text
bound = (range >> 15) × q
if code < bound:  bit = 1,  range = bound
else:             bit = 0,  code = code - bound,  range = range - bound
while range < 2^24:
    range = range × 256
    code  = code × 256 + next byte
```

## Probabilities

A probability is a 22-bit number `p`, which starts at `2^21`, and a count `n`,
which starts at 0. A larger `p` means that 1 is more likely. To **learn** a bit:

```text
r = floor(131072 / (2n + 3))
bit 1:  p = p + (((2^22 - 1 - p) × r) >> 16)
bit 0:  p = p - ((p × r) >> 16)
n = min(n + 1, 255)
```

The products need up to 39 bits.

### Plain bits

A plain bit uses one probability. Decode it with `q = max(p >> 7, 1)`, then learn
it.

### Mixed bits

A mixed bit combines three probabilities, `p0` to `p2`, with a **weight set** of
three weights, `w0` to `w2`. Every weight starts at 26,000.

```text
s_i = stretch(p_i >> 10)
m   = squash((s0×w0 + s1×w1 + s2×w2) >> 16)
bit = decode with q = m × 8
e   = (bit × 4096 - m) × 10
w_i = clamp(w_i + ((s_i × e + 32768) >> 16), -262144, 262144)
```

Then `p0`, `p1`, and `p2` learn the bit, in that order.

`squash(d)` is 4095 when `d > 2047`, and 1 when `d < -2047`. Otherwise:

```text
f = d & 127                 (the low 7 bits, also for negative d)
i = (d >> 7) + 16
squash(d) = (K[i] × (128 - f) + K[i+1] × f + 64) >> 7

K = 1, 2, 3, 6, 10, 16, 27, 45, 73, 120, 194, 310, 488, 747, 1101, 1546,
    2047, 2549, 2994, 3348, 3607, 3785, 3901, 3975, 4022, 4050, 4068,
    4079, 4085, 4089, 4092, 4093, 4094
```

`stretch(p)` is the smallest `x` from -2047 to 2047 with `squash(x) ≥ p`. If there
is none, it is 2047.

### Hashed sets

A hashed set holds `2^18` probabilities. `hash2(a, b)` selects one by the top 18
bits of this result:

```text
h = mul(a, 0x9E3779B1) xor mul(b, 0x85EBCA77)
mul(h xor (h >> 15), 0x2C1B3C6D)
```

### Trees

`Tree(n, W0, T, H, c1, c2)` decodes an `n`-bit number, highest bit first. `W0` is
the number of the first weight set, `T` is a set of `2^n` probabilities, and `H`
is a hashed set.

```text
m = 1
for i = 0 to n - 1:
    m = 2m + mixed bit with weight set W0 + i
             and probabilities T[m], H[hash2(c1, m)], H[hash2(c2, m)]
result = m - 2^n
```

## Colour tables

An indexed file has one table per mode. All the tables are in the colour table
block. Colours are written `R | G<<8 | B<<16 | A<<24`.

The state is `same` (64 probabilities), `T` (8 sets of 256), a hashed set `H`, and
64 weight sets.

Decode the entries in order. For each entry, decode every mode in order. For each
mode, decode channels `ch` 0 to 3, which are R, G, B, and A. For each entry and
mode, start with `last`, `before`, and `grey` at 0.

- `k = ch + 4 × [mode > 0]`
- `pv` is the same channel of the previous entry in this mode, or 0 for the first
  entry.
- `lead` is 0 for mode 0. For other modes, it is the red difference of mode 0 in
  this entry: its red minus the red of its previous entry, modulo 256.

For each channel:

1. For G and B only, decode a plain bit from `same[k + 8×grey + 16×pg]`. Here,
   `pg` is 1 if this channel and the one before it were equal in the previous
   entry of this mode.
   - If the bit is 1, this channel equals the channel before it. Set `grey` to 1
     and `d` to the channel minus `pv`, modulo 256. Go to step 3.
   - If the bit is 0, set `grey` to 0.
2. Decode the difference. The channel is `(pv + d) mod 256`.
   ```text
   d = Tree(8, 8k, T[k], H, k<<28 | last<<8 | 1,
                            k<<28 | before<<16 | lead<<8 | 2)
   ```
3. Set `before` to `last`, and then `last` to `d`.

## Patches

### State

The state of a frame's coder is:

| Name | Contents |
| --- | --- |
| `ref`, `wide`, `near`, `left`, `up` | 128, 64, 64, 32, and 32 probabilities |
| `lit` | `2^bits` probabilities, in indexed files |
| `H` | A hashed set |
| Weight sets | 88 |
| `A` and `B` | Two memories of 65,536 entries. Each entry is a value and a confidence, both starting at 0 |
| Direct state | See [Direct literals](#direct-literals) |

`bits` is the smallest number with `2^bits ≥` the number of colours.

A root starts with new state. Any other frame starts with a copy of the state of
its parent, as it was after the parent's last Patch. Frames with the same parent
do not affect each other. Within a frame, the state continues from one Patch to
the next. The range decoder starts again for each frame, but not for each Patch.

### Neighbours

Decode the pixels of a Patch from left to right, and from top to bottom. Each
pixel uses six neighbours, read from the frame as it is at that moment. They can
lie outside the Patch. A neighbour outside the frame is 0.

```text
         NN
    NW   N   NE
WW  W    •
```

Each pixel also gets an **outcome** `o`, which later pixels use. The outcome is 0
for every pixel outside the current Patch.

```text
x = mul(W, 0x9E3779B1) xor mul(N, 0x85EBCA77) xor mul(NE, 0x27D4EB2F)
y = x xor mul(NW, 0xC2B2AE3D) xor mul(WW, 0x165667B1)
      xor mul(NN, 0xD3A2646D)

a = the entry of A at the top 16 bits of mul(y xor (y >> 15), 0x2C1B3C6D)
b = the entry of B at the top 16 bits of mul(x xor (x >> 15), 0x2C1B3C6D)

shape  = [W = N] + 2×[N = NW] + 4×[N = NE]
around = (o(W) >> 1) | (o(N) >> 1)<<3 | (o(NE) >> 1)<<6
```

Below, `a` and `b` are the values of those entries, and `ca` and `cb` are their
confidences.

### Guesses

The decoder tries up to five guesses for the pixel. Each guess is one bit, and 1
means that the guess is correct. Stop at the first correct guess.

`Guess(g, P, q)` is a mixed bit with weight set `8g + shape` and these
probabilities:

```text
P
H[hash2(g<<28 | around, shape)]
H[hash2(g<<28 | 1<<27 | q, W)]
```

`R` is the value already in the frame at this pixel. `inter` is 1 if a Base or a
Copy has run in this frame. `tried` is 1 if guess 2 was tested for this pixel.

| | Value | Test it when | Bit | Outcome |
| ---: | --- | --- | --- | ---: |
| 1 | `R` | `inter` is 1 | Plain bit from `ref[i]`, with `i` as below | 3 |
| 2 | `a` | Not when `inter` is 1 and `a = R` | `Guess(1, wide[8ca + 2[a=W] + 4[a=N] + inter], a)`, with the exception below | 4 |
| 3 | `b` | Not ruled out | `Guess(2, near[8cb + 2[b=W] + 4[b=N] + tried], b)` | 6 |
| 4 | `W` | Not ruled out, and `W ≠ b` | `Guess(3, left[shape + 8[W=WW]], W)` | 8 |
| 5 | `N` | Not ruled out, `N ≠ b`, and `N ≠ W` | `Guess(4, up[shape + 8[N=NN]], N)` | 10 |

A value is **ruled out** if `inter` is 1 and it equals `R`, or if `tried` is 1 and
it equals `a`.

For guess 1:

```text
i = (o(W) & 1) + 2(o(N) & 1) + 4(o(NE) & 1) + 8(o(NW) & 1)
    + 16[R = a] + 32[R = W] + 64[R = N]
```

**Exception for guess 2.** If `shape = 7`, `a = W`, and `ca = 7`, use a plain bit
from the same `wide` probability. Flat areas then decode faster.

### Literals

If every guess is wrong, the outcome is 0 and the value is coded directly:

- In an indexed file, it is `Tree(bits, 64, lit, H, W | 5<<28, N | 6<<28)`.
- In a direct file, see [Direct literals](#direct-literals).

### Learning the value

After each pixel, update the two entries that `a` and `b` came from: first in `A`,
then in `B`.

1. If the entry's value equals the pixel, add 1 to its confidence, up to 7.
2. Otherwise, if its confidence is more than 1, halve the confidence, rounding
   down.
3. Otherwise, replace the entry with the pixel's value and confidence 0.

### Numbers outside the table

A faulty encoder can produce a number that is not in the colour table. A decoder
must not read outside the table. It should show transparent black.

## Direct literals

In a direct file, the state also has `T` (16 sets of 256 probabilities), a second
hashed set `D`, and 32 more weight sets. These are separate from the sets above.

First, predict each channel from the same channel of W, N, and NW:

```text
if NW ≥ max(W, N):       prediction = min(W, N)
else if NW ≤ min(W, N):  prediction = max(W, N)
else:                    prediction = W + N - NW
```

`g(X)` is the green channel of pixel `X`. Let
`v = |g(W) - g(NW)| + |g(N) - g(NW)|`. Then `ctx` is 0 when `v < 3`, 1 when
`v < 12`, 2 when `v < 40`, and otherwise 3.

In the next block, every difference and sum is modulo 256:

```text
Res(ch, c1, c2) = Tree(8, 8ch, T[4ch + ctx], D,
                       c1 xor ch<<28,
                       c2 xor ch<<28 xor 1<<31)

p1 = (g(W) - g(NW))<<8 | (g(N) - g(NW))
p2 = (g(N) - g(W))<<8  | (g(NE) - g(N))

green difference = Res(0, p1, p2)
r                = Res(1, p1, green difference)
red difference   = r + green difference
blue difference  = Res(2, green difference, r) + green difference
alpha difference = Res(3, 0, 0)
```

Each channel is its prediction plus its difference, modulo 256.

## Showing colours

The stored pixels are always restored exactly. If the file has a colour space,
they need one more step before they are shown as sRGB or Display P3. In an indexed
file, only the colour tables need this step.

1. Change each channel to a linear value from 0 to 1. For a custom space, this is
   the number at that position in the curve, divided by 65,535. The curves are for
   R, G, and B. If there is one curve, use it for all three. For Display P3, with
   `v = channel / 255`, it is:

   ```text
   v ≤ 0.04045:  v / 12.92
   otherwise:    ((v + 0.055) / 1.055) ^ 2.4
   ```

2. Multiply (R, G, B) by the matrix of the file's space. This gives CIE XYZ values
   for a D50 white. A custom matrix is stored in rows, and each number is divided by
   65,536. For Display P3 the matrix is:

   ```text
    0.5151  0.2920  0.1571
    0.2412  0.6922  0.0666
   -0.0011  0.0419  0.7841
   ```

3. Multiply the result by the matrix of the space to show:

   ```text
   sRGB          3.1338561  -1.6168667  -0.4906146
                -0.9787684   1.9161415   0.0334540
                 0.0719453  -0.2289914   1.4052427

   Display P3    2.4039840  -0.9899069  -0.3976415
                -0.8422229   1.7988437   0.0160354
                 0.0482059  -0.0974068   1.2740049
   ```

4. Limit each value to the range 0 to 1, and change it back to a channel. Both
   spaces use the same curve:

   ```text
   v ≤ 0.0031308:  v × 12.92
   otherwise:      1.055 × v ^ (1 / 2.4) - 0.055
   channel = round(255 × result)
   ```

Alpha does not change. Results should be within 1 of these values, because
rounding can differ. If the file and the screen area have the same space, a decoder
should use the stored values directly.

## Clips

A **clip** is a run of images that follow each other in time, such as a menu that opens
under the pointer. Clips add nothing to the file layout. The names of the images say
which of them belong together, and when each one starts. A decoder that does not know
these names can still read the file, and shows the first image of the clip.

The first image has the name of the clip. The name of each later image adds `@` and the
time at which it starts. The name of the last one also says when the clip ends:

| Image name | Shown |
| --- | --- |
| `menu` | From 0 to 400 ms |
| `menu@0400` | From 400 to 480 ms |
| `menu@0480` | From 480 to 560 ms |
| `menu@0560-1500` | From 560 to 1,500 ms |

This clip starts again each time it ends. A number after the end says how often a clip
plays: with `menu@0560-1500x3`, it plays three times.

### Names of later images

The name of a later image is `NAME@T`, `NAME@T-END`, or `NAME@T-ENDxN`:

| Part | Meaning |
| --- | --- |
| `NAME` | The name of the clip, at least 1 byte long |
| `T` | When the image starts, in milliseconds after the start of the clip: 1 to 9 digits |
| `END` | When the clip ends, in the same form |
| `N` | How often the clip plays: 1 to 6 digits, and the first one is not `0` |

The digits are `0` to `9`. An image with any other name is not a later image, and has
no effect on a clip. `icon@2x` is such a name.

### Rules for a clip

An image called `NAME` and all later images with the same `NAME` are a clip if all of
this is true:

1. There is at least one later image.
2. No other image is called `NAME`, and `NAME` is not itself the name of a later image.
3. All times, including the end, have the same number of digits. Shorter numbers have
   zeros in front.
4. Every `T` is more than 0, and no two are equal.
5. The image with the largest `T` has an `END`, which is more than `T`. No other image
   has an `END`.

Otherwise there is no clip, and a reader must treat each of these images as an image on
its own. For example:

| Images in a file | Why there is no clip |
| --- | --- |
| `icon`, `icon@2` | Nothing says when the last one ends |
| `demo`, `demo@50`, `demo@100-150` | The times have different numbers of digits |
| `demo`, `demo`, `demo@100-150` | Two images could be the first one |

The times give the order, wherever the images are in the file. Names are compared byte
by byte. The images of a clip can have different sizes. A file can hold several clips,
and other images as well.

An encoder should store the images of a clip in the order of time, one after the other.
Each image often builds on the one before it. An encoder must keep these chains short
enough for the limits that decoders set, which are in the next section.

## Checks and limits

A decoder must:

- check the header checksum before it uses the header
- check the checksum of each block before it decodes the block
- reject a header with bytes left over, or with fields that run past its end
- reject a header longer than `2^28` bytes, and a block longer than `2^30` bytes

A small file can describe a very large image, so a decoder should also limit the
work for each frame. The reference implementation allows `2^28` pixels in a frame.
It allows four times that for the total area of the frame, its ancestors, and
their Copy and Patch areas. That is enough for a chain of about 270 images of
2400 × 1600 pixels in which little changes.

PAIR does not store 16-bit channels or other metadata. A colour space keeps only what
is needed to show the colours, not the complete original profile.

## Worked example

This complete file is 82 bytes. It holds two images of 4 × 2 pixels, `a` and `b`,
in the modes `light` and `dark`. The images are white with one black pixel, and
the colours are reversed in dark mode. Image `b` has a second black pixel at
(1, 1).

```text
50 41 49 52 01 38 00 02 02 05 6c 69 67 68 74 04
64 61 72 6b 01 61 01 62 02 0c 49 47 dc df 00 04
04 02 02 00 00 04 02 00 05 82 75 3b 5e 01 03 02
01 01 01 01 00 03 ed 30 75 c2 92 15 d9 bf ff 02
bd 38 00 02 e6 0f 90 23 a8 9a a1 ba c7 c6 e8 d3
af c0
```

| Bytes | Meaning |
| --- | --- |
| `50 41 49 52` | `PAIR` |
| `01` | Version 1 |
| `38` | 56 more bytes in the header |
| `00` | An indexed file |
| `02 02` | 2 modes, 2 images |
| `05 6c 69 67 68 74` | Mode name `light` |
| `04 64 61 72 6b` | Mode name `dark` |
| `01 61`, `01 62` | Image names `a` and `b` |
| `02` | 2 colours: black/white and white/black |
| `0c`, `49 47 dc df` | The colour table block has 12 bytes, and its checksum |
| `00` | Frame 0 is a root |
| `04 04 02` | Size: 4 × 2 |
| `02 00 00 04 02` | Patch: 4 × 2 at (0, 0) |
| `00` | End |
| `05`, `82 75 3b 5e` | The block has 5 bytes, and its checksum |
| `01` | Frame 1 has frame 0 as its parent |
| `03` | Base |
| `02 01 01 01 01` | Patch: 1 × 1 at (1, 1) |
| `00` | End |
| `03`, `ed 30 75 c2` | The block has 3 bytes, and its checksum |
| `92 15 d9 bf` | The header checksum |
| `ff 02 bd 38 00 02 e6 0f 90 23 a8 9a` | The colour table block |
| `a1 ba c7 c6 e8` | The block of frame 0 |
| `d3 af c0` | The block of frame 1 |
