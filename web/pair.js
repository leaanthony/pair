// PAIR decoder for browsers and Node. See ../docs/specification.md for the format.
//
//   const file = await openPair('dialogs.pair');   // reads the header
//   await file.load('login', 'dark');              // fetches only what it needs
//   drawPair(file, canvas, 'login', 'dark');       // on the GPU when there is one
//   const rgba = file.rgba('login', 'dark');       // or as plain pixels
//
// decodePair(bytes) does the same for a file already in memory, without load().
//
// Or, in HTML, following the visitor's light/dark setting:
//   <pair-image src="dialogs.pair" name="login"></pair-image>
// Add loading="lazy" to images further down the page.

const LIMIT = 255, TABLE_BITS = 16, HASH_BITS = 18, HASH_SHIFT = 32 - HASH_BITS;
const RECIP = Int32Array.from({ length: LIMIT + 1 }, (_, i) => 131072 / (2 * i + 3));
const KNOTS = [1, 2, 3, 6, 10, 16, 27, 45, 73, 120, 194, 310, 488, 747, 1101, 1546, 2047, 2549, 2994, 3348, 3607, 3785, 3901, 3975, 4022, 4050, 4068, 4079, 4085, 4089, 4092, 4093, 4094];

function squash(d) {
  if (d > 2047) return 4095;
  if (d < -2047) return 1;
  const w = d & 127, i = (d >> 7) + 16;
  return (KNOTS[i] * (128 - w) + KNOTS[i + 1] * w + 64) >> 7;
}

const STRETCH = new Int16Array(4096).fill(2047);
for (let x = -2047, p = 0; x <= 2047; x++) for (const v = squash(x); p <= v; p++) STRETCH[p] = x;
// squash() as a table from -2047. The last entry is for everything above 2047.
const SQUASH = Int16Array.from({ length: 4096 }, (_, i) => squash(i - 2047));

// Adaptive probabilities: a 22-bit chance of a 1 above an 8-bit use count. All
// the arithmetic stays within 32-bit whole numbers, which engines run fastest.
const probs = (n) => new Int32Array(n).fill(1 << 29);
function up(t, i) {
  const x = t[i], n = x & 255, v = 4194303 - (x >> 8), r = RECIP[n];
  t[i] = x + ((Math.imul(v >> 16, r) + (Math.imul(v & 65535, r) >>> 16)) << 8) + (n < LIMIT ? 1 : 0);
}
function down(t, i) {
  const x = t[i], n = x & 255, v = x >> 8, r = RECIP[n];
  t[i] = x - ((Math.imul(v >> 16, r) + (Math.imul(v & 65535, r) >>> 16)) << 8) + (n < LIMIT ? 1 : 0);
}

const weights = (n) => new Int32Array(n * 3).fill(26000);
const clampW = (w) => (w > 262144 ? 262144 : w < -262144 ? -262144 : w);

function hash2(a, b) {
  const h = Math.imul(a, 0x9E3779B1) ^ Math.imul(b, 0x85EBCA77);
  return Math.imul(h ^ (h >>> 15), 0x2C1B3C6D) >>> HASH_SHIFT;
}

class Coder {
  constructor(bytes) {
    this.in = bytes;
    this.pos = 0;
    this.s = Int32Array.of(-1, 0); // range and code
    for (let i = 0; i < 4; i++) this.s[1] = (this.s[1] << 8) | this.next();
  }
  next() { return this.pos < this.in.length ? this.in[this.pos++] : 0; }
  bit(t, i) {
    const s = this.s, bound = Math.imul(s[0] >>> 15, (t[i] >> 15) || 1);
    let range, code = s[1], b = 0;
    if ((code >>> 0) < (bound >>> 0)) { range = bound; b = 1; up(t, i); } else { code = (code - bound) | 0; range = (s[0] - bound) | 0; down(t, i); }
    while ((range >>> 0) < 16777216) { range <<= 8; code = (code << 8) | this.next(); }
    s[0] = range;
    s[1] = code;
    return b;
  }
  mix(w, k, t, i, h, j1, j2) {
    const s0 = STRETCH[t[i] >> 18], s1 = STRETCH[h[j1] >> 18], s2 = STRETCH[h[j2] >> 18], w0 = w[k], w1 = w[k + 1], w2 = w[k + 2];
    const d = (Math.imul(s0, w0) + Math.imul(s1, w1) + Math.imul(s2, w2)) >> 16;
    const q = SQUASH[(d < -2047 ? -2047 : d > 2048 ? 2048 : d) + 2047];
    const s = this.s, bound = Math.imul(s[0] >>> 15, q << 3);
    let range, code = s[1], b = 0, e;
    if ((code >>> 0) < (bound >>> 0)) {
      range = bound; b = 1; e = (4096 - q) * 10;
      up(t, i); up(h, j1); up(h, j2);
    } else {
      code = (code - bound) | 0; range = (s[0] - bound) | 0; e = q * -10;
      down(t, i); down(h, j1); down(h, j2);
    }
    w[k] = clampW(w0 + ((Math.imul(s0, e) + 32768) >> 16));
    w[k + 1] = clampW(w1 + ((Math.imul(s1, e) + 32768) >> 16));
    w[k + 2] = clampW(w2 + ((Math.imul(s2, e) + 32768) >> 16));
    while ((range >>> 0) < 16777216) { range <<= 8; code = (code << 8) | this.next(); }
    s[0] = range;
    s[1] = code;
    return b;
  }
  tree(w, wo, t, to, h, n, c1, c2) {
    const s = this.s;
    let m = 1, range = s[0], code = s[1];
    c1 = Math.imul(c1, 0x9E3779B1);
    c2 = Math.imul(c2, 0x9E3779B1);
    for (let k = wo * 3, end = k + n * 3; k < end; k += 3) {
      const x = Math.imul(m, 0x85EBCA77), a = c1 ^ x, b = c2 ^ x, i = to + m;
      const j1 = Math.imul(a ^ (a >>> 15), 0x2C1B3C6D) >>> HASH_SHIFT, j2 = Math.imul(b ^ (b >>> 15), 0x2C1B3C6D) >>> HASH_SHIFT;
      const s0 = STRETCH[t[i] >> 18], s1 = STRETCH[h[j1] >> 18], s2 = STRETCH[h[j2] >> 18], w0 = w[k], w1 = w[k + 1], w2 = w[k + 2];
      const d = (Math.imul(s0, w0) + Math.imul(s1, w1) + Math.imul(s2, w2)) >> 16;
      const q = SQUASH[(d < -2047 ? -2047 : d > 2048 ? 2048 : d) + 2047];
      const bound = Math.imul(range >>> 15, q << 3);
      let e;
      if ((code >>> 0) < (bound >>> 0)) {
        range = bound; m = (m << 1) | 1; e = (4096 - q) * 10;
        up(t, i); up(h, j1); up(h, j2);
      } else {
        code = (code - bound) | 0; range = (range - bound) | 0; m <<= 1; e = q * -10;
        down(t, i); down(h, j1); down(h, j2);
      }
      w[k] = clampW(w0 + ((Math.imul(s0, e) + 32768) >> 16));
      w[k + 1] = clampW(w1 + ((Math.imul(s1, e) + 32768) >> 16));
      w[k + 2] = clampW(w2 + ((Math.imul(s2, e) + 32768) >> 16));
      while ((range >>> 0) < 16777216) { range <<= 8; code = (code << 8) | this.next(); }
    }
    s[0] = range;
    s[1] = code;
    return m - (1 << n);
  }
  // Codes pixels while every neighbour stays the same and both tables are sure of
  // the next value. Only one probability changes, so nothing is looked up. Returns
  // the next pixel, or its complement if that pixel was coded and did not match.
  flat(t, k, W, NN, n1, n2, cur, hc, pix, at, i, end) {
    const s = this.s;
    let range = s[0], code = s[1], n = t[k] & 255, v = t[k] >> 8, hit = true;
    for (; i < end && n1[i + 1] === W && n2[i] === NN; i++, at++) {
      const bound = Math.imul(range >>> 15, (v >> 7) || 1), r = RECIP[n];
      if (n < LIMIT) n++;
      if ((code >>> 0) < (bound >>> 0)) {
        range = bound;
        const u = 4194303 - v;
        v += Math.imul(u >> 16, r) + (Math.imul(u & 65535, r) >>> 16);
      } else {
        code = (code - bound) | 0;
        range = (range - bound) | 0;
        v -= Math.imul(v >> 16, r) + (Math.imul(v & 65535, r) >>> 16);
        hit = false;
      }
      while ((range >>> 0) < 16777216) { range <<= 8; code = (code << 8) | this.next(); }
      if (!hit) break;
      cur[i] = W;
      pix[at] = W;
      hc[i] = 4;
    }
    s[0] = range;
    s[1] = code;
    t[k] = (v << 8) | n;
    return hit ? i : ~i;
  }
}

// Order in which RGBA channels are coded: green, red, blue, alpha.
class ColourModel {
  constructor() { this.t = probs(4096); this.h = probs(1 << HASH_BITS); this.w = weights(32); }
  channel(c, ch, ctx, a, b) { return c.tree(this.w, ch * 8, this.t, (ch * 4 + ctx) * 256, this.h, 8, a ^ (ch << 28), b ^ (ch << 28) ^ (1 << 31)); }
  code(c, pred, ctx, c1, c2) {
    const dg = this.channel(c, 0, ctx, c1, c2);
    const dr = this.channel(c, 1, ctx, c1, dg) + dg;
    const db = this.channel(c, 2, ctx, dg, (dr - dg) & 255) + dg;
    const da = this.channel(c, 3, ctx, 0, 0);
    return (((pred & 255) + dr) & 255) | ((((pred >>> 8) + dg) & 255) << 8) | ((((pred >>> 16) + db) & 255) << 16) | ((((pred >>> 24) + da) & 255) << 24);
  }
}

class TableModel {
  constructor() { this.same = probs(64); this.t = probs(2048); this.h = probs(1 << HASH_BITS); this.w = weights(64); }
  code(c, prev, second, lead) {
    let out = 0, last = 0, before = 0, grey = 0;
    for (let ch = 0; ch < 4; ch++) {
      const s = ch * 8, pv = (prev >>> s) & 255, k = ch | (second << 2);
      if (ch === 1 || ch === 2) {
        const pg = pv === ((prev >>> (s - 8)) & 255) ? 1 : 0;
        if (c.bit(this.same, k | (grey << 3) | (pg << 4))) {
          const v = (out >>> (s - 8)) & 255;
          grey = 1;
          out |= v << s;
          before = last;
          last = (v - pv) & 255;
          continue;
        }
        grey = 0;
      }
      const d = c.tree(this.w, k * 8, this.t, k * 256, this.h, 8, (k << 28) | (last << 8) | 1, (k << 28) | (before << 16) | (lead << 8) | 2);
      out |= ((pv + d) & 255) << s;
      before = last;
      last = d;
    }
    return out >>> 0;
  }
}

function median(w, n, nw) {
  let out = 0;
  for (let s = 0; s < 32; s += 8) {
    const a = (w >>> s) & 255, b = (n >>> s) & 255, c = (nw >>> s) & 255;
    const lo = a < b ? a : b, hi = a < b ? b : a;
    out |= (c >= hi ? lo : c <= lo ? hi : a + b - c) << s;
  }
  return out;
}

const green = (a, b) => ((a >>> 8) & 255) - ((b >>> 8) & 255);

function learn(v, conf, i, x) {
  if (v[i] === x) { if (conf[i] < 7) conf[i]++; } else if (conf[i] > 1) conf[i] >>= 1; else { v[i] = x; conf[i] = 0; }
}

// Copies a model, so that each branch of the tree learns separately.
function cloneModel(m) {
  const c = Object.create(Object.getPrototypeOf(m));
  for (const [k, v] of Object.entries(m)) {
    c[k] = ArrayBuffer.isView(v) ? v.slice() : v instanceof ColourModel ? cloneModel(v) : v;
  }
  return c;
}

class PixelModel {
  constructor(direct, colours) {
    this.direct = direct;
    this.bits = 0;
    if (!direct) while ((1 << this.bits) < colours) this.bits++;
    this.ref = probs(128);
    this.wide = probs(64);
    this.near = probs(64);
    this.left = probs(32);
    this.up = probs(32);
    this.hash = probs(1 << HASH_BITS);
    this.w = weights(88);
    this.lit = probs(1 << this.bits);
    this.colour = direct ? new ColourModel() : null;
    this.wv = new Int32Array(1 << TABLE_BITS); this.wc = new Uint8Array(1 << TABLE_BITS);
    this.nv = new Int32Array(1 << TABLE_BITS); this.nc = new Uint8Array(1 << TABLE_BITS);
  }

  patch(c, f, rx, ry, rw, rh, inter) {
    const stride = rw + 4, fw = f.w, { hash, w: mw, wv, wc, nv, nc, ref, wide, near } = this;
    // Colours are handled as signed numbers, so that none need more than 32 bits.
    const pix = this.direct ? new Int32Array(f.pix.buffer, f.pix.byteOffset, f.pix.length) : f.pix;
    let n2 = new Int32Array(stride), n1 = new Int32Array(stride), cur = new Int32Array(stride);
    let hn = new Uint8Array(stride), hc = new Uint8Array(stride);
    const load = (dst, y, from, to) => {
      for (let i = from; i < to; i++) {
        const x = rx - 2 + i;
        dst[i] = y >= 0 && x >= 0 && x < fw ? pix[y * fw + x] : 0;
      }
    };
    load(n2, ry - 2, 0, stride);
    load(n1, ry - 1, 0, stride);
    for (let y = 0; y < rh; y++) {
      load(cur, ry + y, 0, 2);
      load(cur, ry + y, 2 + rw, stride);
      let at = (ry + y) * fw + rx, missed = false;
      for (let i = 2; i < rw + 2; i++, at++) {
        const W = cur[i - 1], WW = cur[i - 2], N = n1[i], NW = n1[i - 1], NE = n1[i + 1], NN = n2[i];
        const mix3 = Math.imul(W, 0x9E3779B1) ^ Math.imul(N, 0x85EBCA77) ^ Math.imul(NE, 0x27D4EB2F);
        let hw = mix3 ^ Math.imul(NW, 0xC2B2AE3D) ^ Math.imul(WW, 0x165667B1) ^ Math.imul(NN, 0xD3A2646D);
        hw = Math.imul(hw ^ (hw >>> 15), 0x2C1B3C6D) >>> (32 - TABLE_BITS);
        const hs = Math.imul(mix3 ^ (mix3 >>> 15), 0x2C1B3C6D) >>> (32 - TABLE_BITS);
        const shape = (W === N ? 1 : 0) | (N === NW ? 2 : 0) | (N === NE ? 4 : 0);
        const a = wv[hw], b = nv[hs], flat = shape === 7 && a === W && wc[hw] === 7;
        if (flat && !inter && !missed && W === WW && b === W && nc[hs] === 7) {
          let to = c.flat(wide, 62, W, NN, n1, n2, cur, hc, pix, at, i, rw + 2);
          if (to < 0) { missed = true; to = ~to; }
          // Go round again for the pixel that stopped the run.
          at += to - i - 1;
          i = to - 1;
          continue;
        }
        const around = (hc[i - 1] >> 1) | ((hn[i] >> 1) << 3) | ((hn[i + 1] >> 1) << 6);
        let R = 0, v = 0, kind = 0, tried = false;
        if (inter) {
          R = pix[at];
          const k = (hc[i - 1] & 1) | ((hn[i] & 1) << 1) | ((hn[i + 1] & 1) << 2) | ((hn[i - 1] & 1) << 3) | (R === a ? 16 : 0) | (R === W ? 32 : 0) | (R === N ? 64 : 0);
          if (c.bit(ref, k)) { v = R; kind = 3; }
        }
        if (!kind) {
          if (!(inter && a === R)) {
            tried = true;
            const k = (wc[hw] << 3) | (a === W ? 2 : 0) | (a === N ? 4 : 0) | (inter ? 1 : 0);
            if (missed) missed = false;
            else if (flat ? c.bit(wide, k) : flag(c, mw, hash, 1, wide, k, a, around, shape, W)) { v = a; kind = 4; }
          }
          if (!kind && !(inter && b === R) && !(tried && b === a) && flag(c, mw, hash, 2, near, (nc[hs] << 3) | (b === W ? 2 : 0) | (b === N ? 4 : 0) | (tried ? 1 : 0), b, around, shape, W)) { v = b; kind = 6; }
          if (!kind && !(inter && W === R) && !(tried && W === a) && W !== b && flag(c, mw, hash, 3, this.left, shape | (W === WW ? 8 : 0), W, around, shape, W)) { v = W; kind = 8; }
          if (!kind && !(inter && N === R) && !(tried && N === a) && N !== b && N !== W && flag(c, mw, hash, 4, this.up, shape | (N === NN ? 8 : 0), N, around, shape, W)) { v = N; kind = 10; }
          if (!kind) {
            if (this.direct) {
              const g = Math.abs(green(W, NW)) + Math.abs(green(N, NW));
              v = this.colour.code(c, median(W, N, NW), g >= 40 ? 3 : g >= 12 ? 2 : g >= 3 ? 1 : 0,
                ((green(W, NW) & 255) << 8) | (green(N, NW) & 255), ((green(N, W) & 255) << 8) | (green(NE, N) & 255));
            } else {
              v = c.tree(mw, 64, this.lit, 0, hash, this.bits, W | (5 << 28), N | (6 << 28));
            }
          }
        }
        hc[i] = kind;
        learn(wv, wc, hw, v);
        learn(nv, nc, hs, v);
        pix[at] = v;
        cur[i] = v;
      }
      [n2, n1, cur] = [n1, cur, n2];
      [hn, hc] = [hc, hn];
    }
  }
}

// Codes "is this guess right?" for guess kind g with value q.
function flag(c, w, hash, g, t, k, q, around, shape, W) {
  return c.mix(w, (g * 8 + shape) * 3, t, k, hash, hash2((g << 28) | around, shape), hash2((g << 28) | (1 << 27) | q, W));
}

const CRC = new Uint32Array(256).map((_, i) => {
  for (let k = 0; k < 8; k++) i = i & 1 ? 0xEDB88320 ^ (i >>> 1) : i >>> 1;
  return i;
});

const fail = (why) => { throw new Error('PAIR: ' + why); };

function checksum(bytes) {
  let crc = 0xffffffff;
  for (let i = 0; i < bytes.length; i++) crc = CRC[(crc ^ bytes[i]) & 255] ^ (crc >>> 8);
  return ~crc >>> 0;
}

const SIDE = 65536, MAX_HEADER = 2 ** 28, MAX_BLOCK = 2 ** 30;

class Reader {
  constructor(bytes, pos, end) { Object.assign(this, { bytes, pos, end }); }
  byte() { return this.pos < this.end ? this.bytes[this.pos++] : fail('header is cut short'); }
  num(limit) {
    let v = 0;
    for (let s = 1; s < 2 ** 35; s *= 128) {
      const b = this.byte();
      v += (b & 127) * s;
      if (b < 128) return v <= limit ? v : fail('number out of range');
    }
    return fail('number out of range');
  }
  signed(limit) { const v = this.num(2 * limit); return v % 2 ? -(v + 1) / 2 : v / 2; }
  sum() { return (this.byte() | (this.byte() << 8) | (this.byte() << 16) | (this.byte() << 24)) >>> 0; }
  strings(n) {
    const text = new TextDecoder();
    return Array.from({ length: n }, () => {
      const k = this.num(4096);
      if (k > this.end - this.pos) fail('header is cut short');
      return text.decode(this.bytes.subarray(this.pos, (this.pos += k)));
    });
  }
}

// Full header length, from at least the first 10 bytes of a file.
function headerSize(bytes) {
  if (bytes.length < 10 || String.fromCharCode(...bytes.subarray(0, 4)) !== 'PAIR') fail('not a PAIR file');
  if (bytes[4] !== 1) fail('unsupported version');
  const r = new Reader(bytes, 5, 10), n = r.num(MAX_HEADER);
  return n < 8 ? fail('header is cut short') : r.pos + n;
}

// ------------------------------------------------------------ colour spaces

// Linear RGB to XYZ (D50) for Display P3, and XYZ to linear RGB for each output.
const P3 = [.5151, .2920, .1571, .2412, .6922, .0666, -.0011, .0419, .7841];
const FROM_XYZ = {
  srgb: [3.1338561, -1.6168667, -.4906146, -.9787684, 1.9161415, .0334540, .0719453, -.2289914, 1.4052427],
  'display-p3': [2.4039840, -.9899069, -.3976415, -.8422229, 1.7988437, .0160354, .0482059, -.0974068, 1.2740049],
};

function readSpace(r) {
  const kind = r.byte(), curves = [];
  if (kind === 1) {
    const curve = Float64Array.from({ length: 256 }, (_, i) => (i /= 255) <= .04045 ? i / 12.92 : ((i + .055) / 1.055) ** 2.4);
    return { name: 'display-p3', matrix: P3, curves: [curve, curve, curve] };
  }
  const n = kind === 2 ? r.byte() : 0;
  if (n !== 1 && n !== 3) fail('unknown colour space');
  const matrix = Array.from({ length: 9 }, () => (r.sum() | 0) / 65536);
  for (let c = 0; c < n; c++) curves.push(Float64Array.from({ length: 256 }, () => (r.byte() | (r.byte() << 8)) / 65535));
  return { name: 'custom', matrix, curves: n === 1 ? [curves[0], curves[0], curves[0]] : curves };
}

// Converts packed RGBA colours to 'srgb' or 'display-p3'.
function convertColours(from, data, name) {
  const to = FROM_XYZ[name] || fail('unknown colour space ' + name), m = [], [cr, cg, cb] = from.curves, out = new Uint32Array(data.length);
  for (let r = 0; r < 9; r += 3) for (let c = 0; c < 3; c++) m.push(to[r] * from.matrix[c] + to[r + 1] * from.matrix[3 + c] + to[r + 2] * from.matrix[6 + c]);
  const byte = (v) => 255 * Math.min(1, Math.max(0, v <= .0031308 ? v * 12.92 : 1.055 * v ** (1 / 2.4) - .055)) + .5 | 0;
  for (let i = 0; i < data.length; i++) {
    const v = data[i];
    if (i && v === data[i - 1]) { out[i] = out[i - 1]; continue; }
    const r = cr[v & 255], g = cg[(v >> 8) & 255], b = cb[(v >> 16) & 255];
    out[i] = byte(m[0] * r + m[1] * g + m[2] * b) | (byte(m[3] * r + m[4] * g + m[5] * b) << 8) | (byte(m[6] * r + m[7] * g + m[8] * b) << 16) | (v & 0xff000000);
  }
  return out;
}

const inside = (x, y, w, h, W, H) => (x >= 0 && y >= 0 && w > 0 && h > 0 && x + w <= W && y + h <= H) || fail('rectangle out of range');

function parseHeader(bytes, maxPixels) {
  const size = headerSize(bytes), end = size - 4;
  if (bytes.length < size) fail('header is cut short');
  if (checksum(bytes.subarray(0, end)) !== new Reader(bytes, end, size).sum()) fail('checksum mismatch, the file is damaged');
  const r = new Reader(bytes, 5, end);
  r.num(MAX_HEADER);
  const flags = r.byte();
  if (flags & ~3) fail('unknown flags');
  const direct = (flags & 1) === 1, space = flags & 2 ? readSpace(r) : null;
  const modeCount = r.num(16) || fail('no modes'), imageCount = r.num(16384) || fail('no images');
  const modes = r.strings(modeCount), images = r.strings(imageCount);
  const colours = direct ? 0 : r.num(65536) || fail('no colours');
  let at = size;
  const block = (always) => {
    const n = r.num(MAX_BLOCK), b = { from: at, to: at + n, crc: always || n ? r.sum() : 0, bytes: null };
    at += n;
    return b;
  };
  const table = direct ? null : block(true);
  const frames = [];
  let w = 0, h = 0;
  for (let i = 0; i < (direct ? imageCount * modeCount : imageCount); i++) {
    const back = r.num(i), parent = back ? i - back : -1, ops = [];
    // Work counts every pixel touched from the root to this frame.
    let work = back ? frames[parent].work : 0;
    for (let first = true; ; first = false) {
      const code = r.byte();
      if (code === 0) break;
      if ((code === 1 || code === 3) && !back) fail('operation needs a parent');
      if (code === 4) {
        if (!first) fail('misplaced size');
        w = r.num(SIDE); h = r.num(SIDE);
      } else if (code === 3) {
        if (ops.length) fail('misplaced base');
        ops.push({ code });
      } else if (code === 1) {
        const sx = r.num(SIDE), sy = r.num(SIDE);
        const x = sx + r.signed(SIDE), y = sy + r.signed(SIDE), cw = r.num(SIDE), ch = r.num(SIDE);
        inside(sx, sy, cw, ch, frames[parent].w, frames[parent].h);
        inside(x, y, cw, ch, w, h);
        ops.push({ code, sx, sy, x, y, w: cw, h: ch });
        work += cw * ch;
      } else if (code === 2) {
        const o = { code, x: r.num(SIDE), y: r.num(SIDE), w: r.num(SIDE), h: r.num(SIDE) };
        inside(o.x, o.y, o.w, o.h, w, h);
        ops.push(o);
        work += o.w * o.h;
      } else fail('unknown operation ' + code);
      if (work > 4 * maxPixels) fail('image exceeds the pixel limit');
    }
    if (!w || !h) fail('image has no size');
    work += w * h;
    if (w * h > maxPixels || work > 4 * maxPixels) fail('image exceeds the pixel limit');
    if (direct && i % modeCount && (w !== frames[i - 1].w || h !== frames[i - 1].h)) fail('modes differ in size');
    frames.push({ w, h, parent, ops, work, data: block(false), pix: null, model: null, shared: false });
    if (back) frames[parent].shared = true;
  }
  if (r.pos !== end) fail('header is too long');
  return { modes, images, colours, space, table, frames };
}

const MAX_PIXELS = 2 ** 28;
const littleEndian = new Uint8Array(Uint32Array.of(1).buffer)[0] === 1;

/** Opens a PAIR file held in a Uint8Array. Images are decoded when first used. */
export function decodePair(bytes, maxPixels = MAX_PIXELS) {
  const file = new PairFile(parseHeader(bytes, maxPixels));
  for (const b of file.blocks()) {
    if (b.to > bytes.length) fail('file is cut short');
    file.accept(b, bytes.subarray(b.from, b.to));
  }
  return file;
}

/**
 * Opens a PAIR file by URL, reading the header first. Call load() before using an
 * image. If the server ignores range requests, the whole file is used instead.
 * Set firstBytes to Infinity to ask for the whole file, with an ordinary request.
 */
export async function openPair(url, { maxPixels = MAX_PIXELS, firstBytes = 4096 } = {}) {
  const get = async (from, to) => {
    const r = await fetch(url, to === Infinity ? {} : { headers: { Range: `bytes=${from}-${to - 1}` } });
    if (!r.ok) fail(`could not load ${url} (${r.status})`);
    const bytes = new Uint8Array(await r.arrayBuffer());
    return { bytes, whole: r.status !== 206 };
  };
  let { bytes, whole } = await get(0, firstBytes);
  if (whole) return decodePair(bytes, maxPixels);
  const size = headerSize(bytes);
  if (bytes.length < size) {
    const more = await get(bytes.length, size);
    if (more.whole) return decodePair(more.bytes, maxPixels);
    const all = new Uint8Array(bytes.length + more.bytes.length);
    all.set(bytes);
    all.set(more.bytes, bytes.length);
    bytes = all;
  }
  const file = new PairFile(parseHeader(bytes, maxPixels), get);
  // The initial response may end part way through a block. Keep that
  // prefix, but only expose the block once its checksum has been checked.
  for (const b of file.blocks()) {
    if (b.to <= bytes.length) file.accept(b, bytes.subarray(b.from, b.to));
    else if (b.from < bytes.length) b.prefix = bytes.subarray(b.from);
  }
  return file;
}

const pick = (list, key, what) => {
  const i = typeof key === 'number' ? key : list.indexOf(key);
  return i >= 0 && i < list.length ? i : fail(`no ${what} called ${key}`);
};

// The name of a later image of a clip: CLIP@START, or CLIP@START-END or CLIP@START-ENDxPLAYS for the last.
const LATER = /^(.+)@(\d{1,9})(?:-(\d{1,9})(?:x([1-9]\d{0,5}))?)?$/s;

export class PairFile {
  constructor(header, get) {
    Object.assign(this, header, { get, tables: null, converted: new WeakMap() });
  }
  blocks() { return [...(this.table ? [this.table] : []), ...this.frames.map((f) => f.data)]; }
  accept(b, bytes) {
    if (bytes.length !== b.to - b.from || (bytes.length && checksum(bytes) !== b.crc)) fail('checksum mismatch, the file is damaged');
    b.bytes = bytes;
    b.prefix = null;
  }
  index(image, mode) {
    const i = pick(this.images, image, 'image'), m = pick(this.modes, mode, 'mode');
    return this.table ? [i, m] : [i * this.modes.length + m, m];
  }
  /** Fetches whatever an image needs that is not here yet, or a list of images. */
  async load(image, mode = 0) {
    const need = new Set(this.table ? [this.table] : []), gap = Array.isArray(image) ? 4096 : 0;
    for (const i of [image].flat()) for (let j = this.index(i, mode)[0]; j >= 0; j = this.frames[j].parent) need.add(this.frames[j].data);
    // Neighbouring blocks share a request. For a list, so do those with small gaps, like
    // that of another mode.
    const runs = [];
    for (const b of [...need].filter((b) => !b.bytes && !b.wait).sort((x, y) => x.from - y.from)) {
      if (b.from === b.to) { b.bytes = new Uint8Array(0); continue; }
      const from = b.from + (b.prefix?.length || 0);
      const last = runs[runs.length - 1];
      if (last && from - last.to <= gap) { last.to = b.to; last.blocks.push(b); }
      else runs.push({ from, to: b.to, blocks: [b] });
    }
    for (const run of runs) {
      const job = this.get(run.from, run.to).then(({ bytes, whole }) => {
        if (whole) {
          for (const b of this.blocks()) this.accept(b, bytes.subarray(b.from, b.to));
          return;
        }
        if (bytes.length !== run.to - run.from) fail('wrong range length');
        for (const b of run.blocks) {
          const suffix = bytes.subarray(Math.max(0, b.from - run.from), b.to - run.from);
          if (!b.prefix) {
            this.accept(b, suffix);
            continue;
          }
          const block = new Uint8Array(b.to - b.from);
          block.set(b.prefix);
          block.set(suffix, b.prefix.length);
          this.accept(b, block);
        }
      }).finally(() => { for (const b of run.blocks) b.wait = null; });
      for (const b of run.blocks) b.wait = job;
    }
    await Promise.all([...need].map((b) => b.wait));
    return this;
  }
  /** Decodes a frame and any ancestors not decoded yet, but keeps none that are spare. */
  frame(i, spare) {
    const path = [];
    for (let j = i; j >= 0 && !this.frames[j].pix; j = this.frames[j].parent) path.push(j);
    for (const j of path.reverse()) {
      const f = this.frames[j], q = this.frames[f.parent];
      if (!f.data.bytes) fail('image is not loaded yet; call load() first');
      let model = q ? q.model : new PixelModel(!this.table, this.colours);
      // A patch changes the model even when its data is empty.
      if (q && f.ops.some((o) => o.code === 2)) model = cloneModel(model);
      // A colour number fits in 16 bits. A colour takes 32.
      const c = new Coder(f.data.bytes), out = { w: f.w, h: f.h, pix: new (this.table ? Uint16Array : Uint32Array)(f.w * f.h) };
      let inter = false;
      for (const o of f.ops) {
        if (o.code === 2) { model.patch(c, out, o.x, o.y, o.w, o.h, inter); continue; }
        const r = o.code === 1 ? o : { sx: 0, sy: 0, x: 0, y: 0, w: Math.min(f.w, q.w), h: Math.min(f.h, q.h) };
        for (let y = 0; y < r.h; y++) {
          const s = (r.sy + y) * q.w + r.sx;
          out.pix.set(q.pix.subarray(s, s + r.w), (r.y + y) * f.w + r.x);
        }
        inter = true;
      }
      f.pix = out.pix;
      if (f.shared) f.model = model;
      if (spare?.has(f.parent)) this.forget([f.parent]);
    }
    return this.frames[i];
  }
  /** Forgets decoded frames, keeping the compressed data. */
  forget(list) {
    const frames = list.map((i) => this.frames[i]).filter((f) => f.pix);
    shared?.release(this, frames.map((f) => f.pix));
    for (const f of frames) f.pix = f.model = null;
  }
  /**
   * The clip that starts with an image, or null: its images and when each of them starts,
   * when the last one ends, in milliseconds, and how often it plays, 0 for ever. The names
   * say all that, wherever the images are in the file. If anything is wrong, it is no clip.
   */
  clip(image) {
    const { images } = this, first = pick(images, image, 'image'), name = images[first];
    const later = images.map((s, i) => [i, LATER.exec(s)]).filter(([, m]) => m?.[1] === name).sort(([, a], [, b]) => a[2] - b[2]);
    const starts = [0, ...later.map(([, m]) => +m[2])], [, , at, end, plays] = later.at(-1)?.[1] || [];
    // Only the last image has an end, the times go up, and all have the same number of digits.
    const good = +end > +at && !LATER.test(name) && images.indexOf(name) === images.lastIndexOf(name) &&
      later.every(([, m], i) => !m[3] === !!later[i + 1] && starts[i] < starts[i + 1] && m[2].length === end.length);
    return good ? { name, frames: [first, ...later.map(([i]) => i)], starts, end: +end, plays: +plays || 0 } : null;
  }
  colourTable(mode) {
    if (!this.table) return null;
    if (!this.tables) {
      if (!this.table.bytes) fail('image is not loaded yet; call load() first');
      let size = 1;
      while (size < this.colours) size *= 2;
      const tables = this.modes.map(() => new Uint32Array(size));
      const c = new Coder(this.table.bytes), m = new TableModel(), prev = new Uint32Array(tables.length);
      for (let i = 0; i < this.colours; i++) {
        let lead = 0;
        for (let k = 0; k < tables.length; k++) {
          const v = m.code(c, prev[k], k ? 1 : 0, lead);
          if (!k) lead = (v - prev[0]) & 255;
          tables[k][i] = prev[k] = v;
        }
      }
      this.tables = tables;
    }
    return this.tables[mode];
  }
  /** Finds an image and mode, each given by name or number. */
  find(image, mode = 0) {
    const [i, m] = this.index(image, mode);
    return { frame: this.frame(i), table: this.colourTable(m) };
  }
  /** An image's size, known without loading it. */
  size(image) { const f = this.frames[this.index(image, 0)[0]]; return [f.w, f.h]; }
  /** Forgets decoded pixels, keeping the compressed data. */
  release() {
    shared?.release(this);
    for (const f of this.frames) f.pix = f.model = null;
  }
  /** Colours ready to show in a colour space. Only the table changes in an indexed file. */
  inSpace(data, space) {
    if (!this.space || space === 'original' || space === this.space.name) return data;
    let made = this.converted.get(data);
    if (!made) this.converted.set(data, (made = {}));
    return (made[space] ||= convertColours(this.space, data, space));
  }
  /**
   * One image as straight-alpha RGBA bytes, built on the CPU. The space is
   * 'srgb', 'display-p3', or 'original' for the values stored in the file.
   */
  rgba(image, mode = 0, space = 'srgb') {
    const { frame, table } = this.find(image, mode);
    const palette = table && this.inSpace(table, space);
    const pixels = table ? frame.pix : this.inSpace(frame.pix, space);
    // Always give callers an independent buffer, even for direct frames.
    if (littleEndian) {
      if (!palette) return new Uint8ClampedArray(pixels.slice().buffer);
      const out = new Uint32Array(pixels.length);
      for (let i = 0; i < pixels.length; i++) out[i] = palette[pixels[i]];
      return new Uint8ClampedArray(out.buffer);
    }
    const out = new Uint8ClampedArray(pixels.length * 4), view = new DataView(out.buffer);
    for (let i = 0; i < pixels.length; i++) view.setUint32(i * 4, palette ? palette[pixels[i]] : pixels[i], true);
    return out;
  }
}

// ---------------------------------------------------------------- GPU drawing

const VERTEX = `#version 300 es
void main() { gl_Position = vec4(vec2(gl_VertexID & 1, gl_VertexID >> 1) * 4.0 - 1.0, 0, 1); }`;
// Colour numbers arrive as two bytes; the table is 256 entries wide.
const FRAGMENT = `#version 300 es
precision highp float; precision highp int; precision highp usampler2D;
uniform usampler2D pixels, colours; uniform bool direct; uniform int height;
out vec4 colour;
void main() {
  uvec4 p = texelFetch(pixels, ivec2(gl_FragCoord.x, float(height) - gl_FragCoord.y), 0);
  if (!direct) p = texelFetch(colours, ivec2(p.r, p.g), 0);
  vec4 c = vec4(p) / 255.0;
  colour = vec4(c.rgb * c.a, c.a);
}`;

/** Draws decoded images with WebGL2. One renderer can serve many canvases. */
export class PairRenderer {
  constructor(canvas = new OffscreenCanvas(1, 1)) {
    this.canvas = canvas;
    const gl = this.gl = canvas.getContext('webgl2', { antialias: false, depth: false, preserveDrawingBuffer: true });
    if (!gl) fail('WebGL2 is not available');
    const program = gl.createProgram();
    for (const [type, code] of [[gl.VERTEX_SHADER, VERTEX], [gl.FRAGMENT_SHADER, FRAGMENT]]) {
      const s = gl.createShader(type);
      gl.shaderSource(s, code);
      gl.compileShader(s);
      gl.attachShader(program, s);
    }
    gl.linkProgram(program);
    if (!gl.getProgramParameter(program, gl.LINK_STATUS)) fail('shader failed: ' + gl.getProgramInfoLog(program));
    gl.useProgram(program);
    gl.bindVertexArray(gl.createVertexArray());
    this.at = (n) => gl.getUniformLocation(program, n);
    gl.uniform1i(this.at('pixels'), 0);
    gl.uniform1i(this.at('colours'), 1);
    this.textures = new WeakMap();
  }
  texture(unit, data, w, h) {
    const gl = this.gl;
    gl.activeTexture(gl.TEXTURE0 + unit);
    let t = this.textures.get(data);
    if (t) { gl.bindTexture(gl.TEXTURE_2D, t); return; }
    this.textures.set(data, (t = gl.createTexture()));
    gl.bindTexture(gl.TEXTURE_2D, t);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST);
    let bytes = new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
    const size = data.BYTES_PER_ELEMENT, [stored, sent] = size === 2 ? [gl.RG8UI, gl.RG_INTEGER] : [gl.RGBA8UI, gl.RGBA_INTEGER];
    if (bytes.length < w * h * size) { const b = new Uint8Array(w * h * size); b.set(bytes); bytes = b; }
    gl.pixelStorei(gl.UNPACK_ALIGNMENT, size);
    gl.texImage2D(gl.TEXTURE_2D, 0, stored, w, h, 0, sent, gl.UNSIGNED_BYTE, bytes);
  }
  /** Frees the GPU copies of a file's images. Call before file.release(). */
  release(file, data = [...file.frames.map((f) => f.pix), ...(file.tables || [])].filter(Boolean)) {
    for (const d of data.flatMap((d) => [d, ...Object.values(file.converted.get(d) || {})])) {
      this.gl.deleteTexture(this.textures.get(d) || null);
      this.textures.delete(d);
    }
  }
  /** Draws in 'srgb' or 'display-p3'. Browsers without wide colour use sRGB. */
  draw(file, image, mode = 0, space = 'srgb') {
    const gl = this.gl, { frame, table } = file.find(image, mode);
    if (!('drawingBufferColorSpace' in gl)) space = 'srgb';
    else if (gl.drawingBufferColorSpace !== space) gl.drawingBufferColorSpace = space;
    if (Math.max(frame.w, frame.h) > gl.getParameter(gl.MAX_TEXTURE_SIZE)) fail('image is too large for the GPU');
    if (this.canvas.width !== frame.w) this.canvas.width = frame.w;
    if (this.canvas.height !== frame.h) this.canvas.height = frame.h;
    this.texture(0, table ? frame.pix : file.inSpace(frame.pix, space), frame.w, frame.h);
    if (table) this.texture(1, file.inSpace(table, space), 256, Math.ceil(table.length / 256));
    gl.uniform1i(this.at('direct'), table ? 0 : 1);
    gl.uniform1i(this.at('height'), frame.h);
    gl.viewport(0, 0, frame.w, frame.h);
    gl.drawArrays(gl.TRIANGLES, 0, 3);
  }
}

let shared, wideExact;

// Whether Display P3 survives the copy from the GPU to a canvas. Safari changes
// some values by up to 2, so there the CPU draws files that have a colour space.
function testWide(renderer) {
  const size = 64, pix = Uint32Array.from({ length: size * size }, (_, i) => (0xff000000 | Math.imul(i, 0x9E3779B1) >>> 8) >>> 0);
  const frame = { w: size, h: size, pix };
  renderer.draw({ find: () => ({ frame, table: null }), inSpace: (d) => d }, 0, 0, 'display-p3');
  const ctx = new OffscreenCanvas(size, size).getContext('2d', { colorSpace: 'display-p3' });
  ctx.drawImage(renderer.canvas, 0, 0);
  const seen = new Uint32Array(ctx.getImageData(0, 0, size, size, { colorSpace: 'display-p3' }).data.buffer);
  return pix.every((v, i) => v === seen[i]);
}

// Browsers skip pixels when they show a canvas at less than half its size, which leaves
// gaps in small text. This says how often to halve an image before that.
const halvings = (w, shown) => shown > 0 ? Math.max(0, Math.ceil(Math.log2(w / shown)) - 1) : 0;

/** Averages the pixels of a canvas that will be shown as one. */
function smooth(ctx, times, colorSpace) {
  const { canvas } = ctx;
  let from = canvas;
  while (times--) {
    // Each size gets its own canvas. Beside a smaller image, Chrome would mix the empty
    // part of a canvas into the edges.
    const half = new OffscreenCanvas(Math.ceil(from.width / 2), Math.ceil(from.height / 2));
    half.getContext('2d', { colorSpace }).drawImage(from, 0, 0, half.width, half.height);
    from = half;
  }
  ctx.globalCompositeOperation = 'copy';
  ctx.drawImage(from, 0, 0, canvas.width, canvas.height);
  ctx.globalCompositeOperation = 'source-over';
}

/**
 * Draws an image into a canvas, on the GPU if possible. Returns which was used. If the
 * page shows the canvas at less than half its size, also give the width it has there in
 * screen pixels, so that small text stays readable.
 */
export function drawPair(file, canvas, image, mode = 0, shown = 0) {
  const [w, h] = file.size(image), times = halvings(w, shown);
  if (canvas.width !== w) canvas.width = w;
  if (canvas.height !== h) canvas.height = h;
  // Browsers allow few WebGL contexts, so all canvases share one.
  if (shared === undefined || (shared && shared.gl.isContextLost())) {
    try { shared = new PairRenderer(); } catch { shared = null; }
  }
  // A canvas keeps the space it was first given, and old browsers have only sRGB.
  const ctx = canvas.getContext('2d', { colorSpace: file.space ? 'display-p3' : 'srgb' });
  const wide = ctx.getContextAttributes?.().colorSpace === 'display-p3', space = file.space && wide ? 'display-p3' : 'srgb';
  let used = 'cpu';
  if (shared) {
    try {
      if (space !== 'srgb' && !(wideExact ??= testWide(shared))) throw new Error('not exact');
      shared.draw(file, image, mode, space);
      ctx.clearRect(0, 0, w, h);
      ctx.drawImage(shared.canvas, 0, 0);
      used = 'gpu';
    } catch { /* fall through to the CPU */ }
  }
  if (used === 'cpu') ctx.putImageData(new ImageData(file.rgba(image, mode, space), w, h, { colorSpace: space }), 0, 0);
  if (times && globalThis.OffscreenCanvas) smooth(ctx, times, space);
  return used;
}

if (typeof customElements !== 'undefined' && !customElements.get('pair-image')) {
  // Share a URL only while at least one element still uses it.
  const files = new Map();
  function acquire(url, user, options) {
    let entry = files.get(url);
    if (!entry) files.set(url, entry = { url, users: new Set(), ready: openPair(url, options) });
    entry.users.add(user);
    return entry;
  }
  function drop(entry, user) {
    if (!entry) return;
    entry.users.delete(user);
    if (!entry.users.size) files.delete(entry.url);
    trim(entry);
  }
  // Decoded pixels stay only while an element that uses the file is about to show it.
  function trim(entry) {
    entry?.ready.then((file) => { if ([...entry.users].every((user) => user.far)) file.release(); }, () => {});
  }
  // Which image of a clip is shown at a time.
  const place = ({ starts }, time) => { let i = 0; while (starts[i + 1] <= time) i++; return i; };
  const dark = matchMedia('(prefers-color-scheme: dark)'), still = matchMedia('(prefers-reduced-motion: reduce)');
  // These say which elements are less than a screen away, and which clips are in view. Older
  // browsers only have the root margin, which has no effect in a part of the page that
  // scrolls by itself. Setting both would multiply them. An element in a line of text is only
  // as high as that line, so they watch its canvas as soon as it has one.
  const Watcher = globalThis.IntersectionObserver;
  const watcher = (tell, margin) => Watcher && new Watcher((changes) => {
    for (const { target, isIntersecting } of changes) if (target.isConnected) (target[tell] ? target : target.parentNode)[tell]?.(isIntersecting);
  }, { ['scrollMargin' in Watcher.prototype ? 'scrollMargin' : 'rootMargin']: margin });
  const near = watcher('moved', '100%'), view = watcher('seen', '0%');
  // Runs after layout and before the page is painted. A cropped image can be shown
  // larger than its box is wide.
  const sizes = globalThis.ResizeObserver && new ResizeObserver((changes) => {
    for (const { target: canvas, contentRect: { width, height } } of changes) {
      if (width) canvas.parentNode?.resized?.(Math.max(width, height * canvas.width / canvas.height) * devicePixelRatio);
    }
  });
  function watch(canvas) {
    // Screen pixels also change with the zoom level. Safari cannot watch them.
    try { sizes?.observe(canvas, { box: 'device-pixel-content-box' }); } catch { sizes.observe(canvas); }
  }
  // Print the images that were shown before, wherever the page is now.
  const each = (run) => () => { for (const { users } of files.values()) users.forEach(run); };
  addEventListener('beforeprint', each((user) => { if (user.resting && user.picture) user.draw(); }));
  addEventListener('afterprint', each((user) => { if (user.far) user.rest(); }));
  customElements.define('pair-image', class extends HTMLElement {
    static observedAttributes = ['src', 'name', 'mode', 'loading', 'autoplay'];
    connectedCallback() {
      this.update = () => this.render();
      dark.addEventListener('change', this.update);
      near?.observe(this.canvas ?? this);
      this.render();
    }
    disconnectedCallback() {
      dark.removeEventListener('change', this.update);
      near?.unobserve(this);
      if (this.canvas) for (const one of [near, view, sizes]) one?.unobserve(this.canvas);
      this.near = this.inView = false;
      this.detach();
    }
    turn = 0;
    shown = 0;
    clip = null;
    time = 0; // in the clip, in milliseconds
    played = 0; // how often
    paused = true;
    beat = 0;
    /** Whether the image is lazy and more than a screen away. */
    get far() { return !!near && !this.near && this.getAttribute('loading') === 'lazy'; }
    moved(isNear) {
      this.near = isNear;
      if (this.far) this.rest();
      else if (this.resting) this.render();
    }
    /** Keeps only the compressed file and the size, until the image is near again. */
    rest() {
      this.turn++;
      this.beat++;
      this.resting = true;
      // A new width frees the pixels. The old one keeps the page as it is.
      if (this.canvas) { const { width } = this.canvas; this.canvas.width = 0; this.canvas.width = width; }
      trim(this.entry);
    }
    resized(shown) {
      const { width } = this.canvas, redraw = halvings(width, shown) !== halvings(width, this.shown);
      this.shown = shown;
      if (redraw && this.picture && !this.resting) this.draw();
    }
    draw() {
      if (this.clip) this.step();
      this.dataset.drawn = drawPair(...this.picture, this.shown);
    }
    /** Decodes an image of a clip, and forgets those that nobody needs for the next ones. */
    step() {
      const [file, , image, mode] = this.picture, at = (i, m) => file.index(i, m)[0], keep = new Set();
      for (const { clip, time, picture } of this.entry.users) {
        if (!clip) continue;
        const all = clip.frames.map((i) => at(i, picture[3])), next = new Set(all.splice(place(clip, time) + 1));
        keep.add(all.pop());
        for (const i of next) if (!next.has(file.frames[i].parent)) keep.add(file.frames[i].parent);
      }
      const spare = new Set(this.clip.frames.slice(1).flatMap((i) => file.modes.map((_, m) => at(i, m))).filter((i) => !keep.has(i)));
      file.frame(at(image, mode), spare);
      file.forget([...spare]);
    }
    /** Plays the clip from the image shown, or from the start if it has ended. */
    play() {
      if (this.time >= this.clip?.end) this.time = 0;
      this.paused = false;
      this.run();
    }
    pause() {
      this.paused = true;
      this.run();
    }
    /** Shows the image for a time in milliseconds, and plays on from there if the clip plays. */
    seek(ms) {
      this.time = Math.max(0, ms) || 0;
      this.run();
    }
    seen(inView) {
      this.inView = inView;
      if (inView) this.run();
      else this.beat++;
    }
    /** Shows the image for the time, and the next ones while the clip plays and is in view. */
    async run() {
      const beat = ++this.beat, { clip, picture } = this;
      if (!clip || this.resting) return; // render() calls this again
      const { frames, starts, end, plays } = clip, [file, canvas, , mode] = picture;
      canvas.setAttribute('aria-pressed', !this.paused);
      let due = performance.now(), asked = 0;
      try {
        for (;;) {
          const i = place(clip, this.time), next = starts[i + 1] ?? end;
          await file.load([frames[i]], mode);
          if (beat !== this.beat) return;
          picture[2] = frames[i];
          this.draw();
          if (this.paused || (view && !this.inView)) return;
          // Ask for many at once, in good time.
          if (i + 25 >= asked) file.load(frames.slice(i, asked = i + 50), mode).catch(() => {});
          // Every image is shown. If the computer is too slow for that, so is the clip.
          due = Math.max(due, performance.now() - 50) + next - this.time;
          await new Promise((go) => setTimeout(requestAnimationFrame, due - performance.now() - 10, go));
          if (beat !== this.beat) return;
          this.time = next;
          if (next < end) continue;
          if (++this.played === plays) {
            this.played = 0;
            this.pause();
            this.dispatchEvent(new Event('ended'));
            return;
          }
          this.time = 0;
        }
      } catch (e) {
        if (beat !== this.beat) return;
        this.paused = true;
        canvas.setAttribute('aria-pressed', false);
        console.error(e);
        this.dispatchEvent(new Event('error'));
      }
    }
    detach() {
      this.turn++;
      this.beat++;
      drop(this.entry, this);
      this.entry = this.picture = this.clip = null;
    }
    attributeChangedCallback(key) {
      if (key !== 'mode' && key !== 'loading') {
        // This is a new start, by itself or not.
        this.beat++;
        this.time = this.played = 0;
        this.paused = still.matches || this.getAttribute('autoplay') === null;
      }
      if (this.isConnected) this.render();
    }
    async render() {
      const src = this.getAttribute('src');
      if (!src) return this.detach();
      const turn = ++this.turn;
      try {
        const url = new URL(src, document.baseURI).href;
        if (this.entry?.url !== url) {
          drop(this.entry, this);
          this.entry = this.picture = this.clip = null;
        }
        this.resting = this.far;
        if (this.resting) {
          // An element that was just moved has no file. It keeps its picture until the
          // observer says where it is now.
          if (this.entry) this.rest();
          return;
        }
        // Without a name, the file most likely has one image, so ask for all of it at once.
        this.entry ??= acquire(url, this, this.getAttribute('name') === null ? { firstBytes: Infinity } : {});
        const file = await this.entry.ready;
        if (turn !== this.turn) return;
        const wanted = this.getAttribute('mode') || (dark.matches ? 'dark' : 'light');
        const mode = file.modes.includes(wanted) ? wanted : 0, name = this.getAttribute('name') ?? 0;
        const clip = file.clip(name), image = clip ? clip.frames[place(clip, this.time)] : name;
        await file.load(image, mode);
        if (turn !== this.turn) return;
        const canvas = this.canvas && !this.canvas.onclick === !clip ? this.canvas : document.createElement('canvas');
        canvas.style.maxWidth = '100%';
        canvas.setAttribute('role', clip ? 'button' : 'img');
        canvas.setAttribute('aria-label', this.getAttribute('alt') || '');
        this.clip = clip;
        this.picture = [file, canvas, image, mode];
        this.draw();
        // Whatever was inside the element was the fallback.
        if (this.canvas !== canvas) {
          near?.unobserve(this);
          this.replaceChildren((this.canvas = canvas));
          near?.observe(canvas);
        }
        watch(canvas);
        if (clip) {
          // There has to be a way to stop anything that moves for longer than five seconds.
          canvas.tabIndex = 0;
          canvas.style.cursor = 'pointer';
          canvas.onclick = () => this.paused ? this.play() : this.pause();
          canvas.onkeydown = (e) => {
            if (e.key !== ' ' && e.key !== 'Enter') return;
            e.preventDefault();
            if (!e.repeat) canvas.click();
          };
          view?.observe(canvas);
          this.run();
        }
        this.dispatchEvent(new Event('load'));
      } catch (e) {
        if (turn !== this.turn) return;
        this.detach();
        console.error(e);
        this.dispatchEvent(new Event('error'));
      }
    }
  });
}
