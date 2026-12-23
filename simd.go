package pair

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
