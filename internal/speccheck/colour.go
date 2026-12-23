package speccheck

import "math"

// colourSpace reads the colour space field and returns the conversion to sRGB
// that the specification describes.
func (r *headerReader) colourSpace() func(uint32) uint32 {
	toXYZ := [9]float64{.5151, .2920, .1571, .2412, .6922, .0666, -.0011, .0419, .7841}
	var curve [3][256]float64
	switch r.byte() {
	case 1:
		for c := range curve {
			for i := range curve[c] {
				v := float64(i) / 255
				if v <= .04045 {
					curve[c][i] = v / 12.92
				} else {
					curve[c][i] = math.Pow((v+.055)/1.055, 2.4)
				}
			}
		}
	case 2:
		n := int(r.byte())
		for i := range toXYZ {
			toXYZ[i] = float64(int32(r.crc())) / 65536
		}
		for c := range n {
			for i := range curve[c] {
				curve[c][i] = float64(int(r.byte())+int(r.byte())*256) / 65535
			}
		}
		if n == 1 {
			curve[1], curve[2] = curve[0], curve[0]
		}
	default:
		panic("unknown colour space")
	}
	fromXYZ := [9]float64{
		3.1338561, -1.6168667, -.4906146,
		-.9787684, 1.9161415, .0334540,
		.0719453, -.2289914, 1.4052427,
	}
	return func(v uint32) uint32 {
		linear := [3]float64{curve[0][v&255], curve[1][v>>8&255], curve[2][v>>16&255]}
		var xyz [3]float64
		for i := range 9 {
			xyz[i/3] += toXYZ[i] * linear[i%3]
		}
		out := v &^ 0xffffff
		for c := range 3 {
			x := 0.0
			for i := range 3 {
				x += fromXYZ[c*3+i] * xyz[i]
			}
			if x <= .0031308 {
				x *= 12.92
			} else {
				x = 1.055*math.Pow(x, 1/2.4) - .055
			}
			out |= uint32(math.Round(255*math.Min(1, math.Max(0, x)))) << (8 * c)
		}
		return out
	}
}
