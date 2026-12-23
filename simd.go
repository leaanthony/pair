package pair

import "encoding/binary"

// Plain Go versions of the assembly routines, used where there is no assembly
// and as the reference in tests.

func diffCountGo(a, b []uint32) int {
	b = b[:len(a)]
	n := 0
	for i, v := range a {
		if v != b[i] {
			n++
		}
	}
	return n
}

func expandGo(dst, src, table []uint32) {
	dst = dst[:len(src)]
	for i, v := range src {
		dst[i] = table[v]
	}
}

func expandBytesGo(src, table []uint32) []byte {
	out := make([]byte, len(src)*4)
	for i, v := range src {
		binary.LittleEndian.PutUint32(out[4*i:], table[v])
	}
	return out
}
