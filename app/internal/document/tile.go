package document

import (
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)

// tile is a square of a picture, or of many. It is packed much like the QOI format does it,
// which takes little time: most of what a screen shows is the same colour again, or the
// same as in the row above. This is only for the memory. In a file there is a better way.
type tile struct{ data []byte }

const tileSide = 64

// size is how much memory it takes.
func (t *tile) size() int { return len(t.data) + 24 }

// The first byte of each step says what it is.
const (
	opSeen  = 0x00 // 64 of them: the colour in this place of the table of those seen
	opNear  = 0x40 // 64: red, green and blue are up to 2 less or 1 more
	opFar   = 0x80 // 64: green is up to 32 less or 31 more, and the next byte has the others
	opAgain = 0xc0 // 31: the same colour, so many times
	opAbove = 0xdf // 31: what is above, for so many pixels
	opRGB   = 0xfe // three bytes follow
	opRGBA  = 0xff // four bytes follow
)

// pixels are those of a tile, row by row, with the bytes as they are in a picture.
type pixels [tileSide * tileSide]uint32

func (p *pixels) bytes() []byte { return unsafe.Slice((*byte)(unsafe.Pointer(p)), len(p)*4) }

// slot is a colour's place in the table.
func slot(c uint32) uint32 { return c * 0x9e3779b1 >> 26 }

// packTile appends the pixels to out, whose rows are so wide. The same pixels always give
// the same bytes.
func packTile(out []byte, px []uint32, wide int) []byte {
	var seen [64]uint32
	var last uint32
	for i := 0; i < len(px); {
		c, again, above := px[i], 0, 0
		if c == last {
			for again = 1; i+again < len(px) && px[i+again] == c; again++ {
			}
		}
		if i >= wide {
			up := px[i-wide : len(px)-wide]
			for j, d := range px[i:] {
				if up[j] != d {
					break
				}
				above++
			}
		}
		if above > again {
			out = count(out, opAbove, above)
			i += above
			last = px[i-1]
			seen[slot(last)] = last
			continue
		}
		if again > 0 {
			out = count(out, opAgain, again)
			i += again
			continue
		}
		i++
		at := slot(c)
		if seen[at] == c {
			out = append(out, opSeen|byte(at))
			last = c
			continue
		}
		seen[at] = c
		if c>>24 != last>>24 {
			out = append(out, opRGBA, byte(c), byte(c>>8), byte(c>>16), byte(c>>24))
			last = c
			continue
		}
		r, g, b := int8(byte(c)-byte(last)), int8(byte(c>>8)-byte(last>>8)), int8(byte(c>>16)-byte(last>>16))
		last = c
		if r >= -2 && r < 2 && g >= -2 && g < 2 && b >= -2 && b < 2 {
			out = append(out, opNear|byte(r+2)<<4|byte(g+2)<<2|byte(b+2))
			continue
		}
		if r, b := r-g, b-g; g >= -32 && g < 32 && r >= -8 && r < 8 && b >= -8 && b < 8 {
			out = append(out, opFar|byte(g+32), byte(r+8)<<4|byte(b+8))
			continue
		}
		out = append(out, opRGB, byte(c), byte(c>>8), byte(c>>16))
	}
	return out
}

// count writes a number of 1 or more, with digits from 1 to 31, the lowest first.
func count(out []byte, op byte, n int) []byte {
	for ; n > 0; n = (n - 1) / 31 {
		out = append(out, op+byte((n-1)%31))
	}
	return out
}

// unpack is the way back.
func (t *tile) unpack(px []uint32, wide int) {
	var seen [64]uint32
	var last uint32
	in := t.data
	for i, at := 0, 0; i < len(px); {
		op := in[at]
		at++
		switch {
		case op < opNear:
			last = seen[op]
		case op < opFar:
			last = shift(last, op>>4&3-2, op>>2&3-2, op&3-2)
		case op < opAgain:
			g, rest := op&63-32, in[at]
			at++
			last = shift(last, g+rest>>4-8, g, g+rest&15-8)
		case op == opRGB:
			last = last&0xff000000 | uint32(in[at]) | uint32(in[at+1])<<8 | uint32(in[at+2])<<16
			at += 3
		case op == opRGBA:
			last = uint32(in[at]) | uint32(in[at+1])<<8 | uint32(in[at+2])<<16 | uint32(in[at+3])<<24
			at += 4
		default:
			first := byte(opAgain)
			if op >= opAbove {
				first = opAbove
			}
			n := int(op-first) + 1
			for by := 31; at < len(in) && in[at] >= first && in[at] < first+31; at++ {
				n += (int(in[at]-first) + 1) * by
				by *= 31
			}
			if part := px[i : i+n]; first == opAgain {
				for j := range part {
					part[j] = last
				}
			} else {
				for j := 0; j < n; { // the rows above may be in it themselves
					j += copy(part[j:min(n, j+wide)], px[i+j-wide:])
				}
				last = part[n-1]
				seen[slot(last)] = last
			}
			i += n
			continue
		}
		seen[slot(last)] = last
		px[i] = last
		i++
	}
}

// shift changes a colour by a little, and leaves alpha.
func shift(c uint32, r, g, b byte) uint32 {
	return c&0xff000000 | uint32(byte(c)+r) | uint32(byte(c>>8)+g)<<8 | uint32(byte(c>>16)+b)<<16
}

// spread does n things, with all processors.
func spread(n int, do func(i int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(n, runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			for i := int(next.Add(1)); i <= n; i = int(next.Add(1)) {
				do(i - 1)
			}
		})
	}
	wg.Wait()
}
