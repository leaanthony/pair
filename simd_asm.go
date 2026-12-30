//go:build (arm64 || amd64) && !purego

package pair

import "unsafe"

//go:noescape
func diffCountAsm(a, b *uint32, n int) int

//go:noescape
func expandAsm(dst, src, table *uint32, n int)

// diffCount returns how many elements differ. b must be at least as long as a.
func diffCount(a, b []uint32) int {
	if len(a) == 0 {
		return 0
	}
	b = b[:len(a)]
	return diffCountAsm(&a[0], &b[0], len(a))
}

// expand sets dst[i] = table[src[i]]. Every src value must be a valid index;
// the assembly does not check. dst and src may be the same slice.
func expand(dst, src, table []uint32) {
	if len(src) == 0 {
		return
	}
	dst = dst[:len(src)]
	expandAsm(&dst[0], &src[0], &table[0], len(src))
}

// packed gives RGBA bytes as colours, without a copy if they lie well in memory.
func packed(b []byte) []uint32 {
	if len(b) < 4 || uintptr(unsafe.Pointer(&b[0]))%4 != 0 {
		return bytesToPacked(b)
	}
	return unsafe.Slice((*uint32)(unsafe.Pointer(&b[0])), len(b)/4)
}

// expandBytes is expand into new bytes, with the lowest byte of each value
// first. Both processors keep numbers in that order, so the bytes can be used
// as they are. As with expand, every src value must be a valid index.
func expandBytes(src, table []uint32) []byte {
	if len(src) == 0 {
		return nil
	}
	out := make([]uint32, len(src))
	expand(out, src, table)
	return unsafe.Slice((*byte)(unsafe.Pointer(&out[0])), len(out)*4)
}
