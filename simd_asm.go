//go:build (arm64 || amd64) && !purego

package pair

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
