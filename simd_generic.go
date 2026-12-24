//go:build !(arm64 || amd64) || purego

package pair

func diffCount(a, b []uint32) int            { return diffCountGo(a, b) }
func expand(dst, src, table []uint32)        { expandGo(dst, src, table) }
func expandBytes(src, table []uint32) []byte { return expandBytesGo(src, table) }
