package document

import "math"

// Sums with colours, each of which is a pixel as it is in memory: red is in the lowest byte.

func channels(c uint32) (v [3]float64) {
	for i := range v {
		v[i] = float64(c >> (8 * i) & 255)
	}
	return v
}

func pixel(v [3]float64) uint32 {
	out := uint32(255) << 24
	for i := range v {
		out |= uint32(min(255, max(0, v[i]))+.5) << (8 * i)
	}
	return out
}

// light is how bright a colour is, from 0 to 1.
func light(c uint32) float64 {
	v := channels(c)
	return (.299*v[0] + .587*v[1] + .114*v[2]) / 255
}

// apartBy is how far two colours are apart in the channel where that is most.
func apartBy(a, b uint32) (most int) {
	for i := 0; i < 24; i += 8 {
		d := int(a>>i&255) - int(b>>i&255)
		most = max(most, d, -d)
	}
	return most
}

func distance(a, b uint32) float64 {
	v, w := channels(a), channels(b)
	return math.Sqrt((v[0]-w[0])*(v[0]-w[0]) + (v[1]-w[1])*(v[1]-w[1]) + (v[2]-w[2])*(v[2]-w[2]))
}

// blend is a colour between two others: so much of the second.
func blend(a, b uint32, part float64) uint32 {
	v, w := channels(a), channels(b)
	for i := range v {
		v[i] += (w[i] - v[i]) * part
	}
	return pixel(v)
}

// share says how much of b is in a colour between a and b, and how far that is from the line
// between the two.
func share(a, b, c uint32) (part, off float64) {
	from, to, at := channels(a), channels(b), channels(c)
	sum, dot := 0., 0.
	for i := range from {
		sum += (to[i] - from[i]) * (to[i] - from[i])
		dot += (to[i] - from[i]) * (at[i] - from[i])
	}
	if sum == 0 {
		return 0, math.Inf(1)
	}
	part = min(1, max(0, dot/sum))
	for i := range from {
		d := at[i] - from[i] - part*(to[i]-from[i])
		off += d * d
	}
	return part, math.Sqrt(off)
}

// stands says that a colour stands out from what it lies on about as much as it did there.
func stands(on, c ground) bool {
	was, is := float64(apartBy(c.was, on.was))/255, float64(apartBy(c.is, on.is))/255
	if is > 1.8*was+.1 {
		return false
	}
	was, is = math.Abs(light(c.was)-light(on.was)), math.Abs(light(c.is)-light(on.is))
	return was < .25 || is > .5*was
}

// shadow says that a colour can be another one with a shadow on it: it has lost as much of its red,
// of its green and of its blue.
func shadow(on, c uint32) bool {
	from, to := channels(on), channels(c)
	low, high := 1., 0.
	for i := range from {
		if to[i] > from[i]+1 {
			return false
		}
		lost := (from[i] - to[i]) / max(128, from[i]) // of something dark, there is no telling how much it was
		low, high = min(low, lost), max(high, lost)
	}
	return high-low < .06
}

// shaded is the same shadow in the other theme.
func shaded(on ground, c uint32) uint32 {
	from, to, at := channels(on.was), channels(on.is), channels(c)
	for i := range to {
		to[i] *= min(1, 1-(from[i]-at[i])/max(128, from[i]))
	}
	return pixel(to)
}

// tinted is for a colour that nobody has seen in the other theme. It is taken as so much of a strong
// colour over what it lies on, and is as much of that over what this became. Where light became
// dark, black becomes white.
func tinted(on ground, c uint32) uint32 {
	from, to, at := channels(on.was), channels(on.is), channels(c)
	part := 0.
	for i := range at {
		if d := at[i] - from[i]; d > 0 {
			part = max(part, d/max(128, 255-from[i]))
		} else {
			part = max(part, -d/max(128, from[i]))
		}
	}
	if part == 0 {
		return on.is
	}
	strong, low, high := from, 255., 0.
	for i := range strong {
		strong[i] = min(255, max(0, from[i]+(at[i]-from[i])/part))
		low, high = min(low, strong[i]), max(high, strong[i])
	}
	turns := min(1, max(0, (math.Abs(light(on.is)-light(on.was))-.15)/.3))
	grey := turns * (1 - min(1, max(0, (high-low)/255-.15)/.35)) // a blue stays blue
	for i := range to {
		strong[i] = min(255, max(0, strong[i]+grey*(255-low-high)))
		to[i] += part * (strong[i] - to[i])
	}
	// It has to stand out from there about as well as it did.
	want, has := .7*math.Abs(light(c)-light(on.was)), light(pixel(to))
	if off := math.Abs(has - light(on.is)); off < want {
		end := 255.
		if light(on.was) < light(c) == (turns > .5) {
			end = 0
		}
		more := min(1, (want-off)/max(.01, math.Abs(end/255-has)))
		for i := range to {
			to[i] += more * (end - to[i])
		}
	}
	return pixel(to)
}
