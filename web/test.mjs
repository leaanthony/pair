// Checks the JavaScript and Go WASM decoders against pixels unpacked by the
// native Go decoder. Usage: node web/test.mjs file.pair folder-of-raw-pixels
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { decodePair, openPair } from './pair.js';

const [, , path, raw, wasm, exec] = process.argv;
const bytes = new Uint8Array(readFileSync(path));
let t = performance.now();
let file;
const times = [];
for (let i = 0; i < 5; i++) { t = performance.now(); file = decodePair(bytes); file.images.forEach((_, i) => file.modes.forEach((_, m) => file.find(i, m))); times.push(Math.round(performance.now() - t)); }
let go;
if (wasm) {
  await import(exec);
  const g = new globalThis.Go();
  const { instance } = await WebAssembly.instantiate(readFileSync(wasm), g.importObject);
  g.run(instance);
  t = performance.now();
  go = globalThis.pairDecode(bytes);
  if (go instanceof Error) throw go;
  console.log('go wasm decode ms', Math.round(performance.now() - t));
}
let checked = 0;
file.images.forEach((_, i) => {
  const [w, h] = file.size(i);
  if (w * h * 4 !== readFileSync(`${raw}/${i}.0.rgba`).length) throw new Error('wrong size: image ' + i);
});
file.images.forEach((_, i) => file.modes.forEach((_, m) => {
  const want = readFileSync(`${raw}/${i}.${m}.rgba`);
  const pixels = file.rgba(i, m, 'original');
  assert(Buffer.from(pixels.buffer).equals(want), `JS differs: image ${i} mode ${m}`);
  pixels[0] ^= 255;
  assert.equal(file.rgba(i, m, 'original')[0], want[0], 'returned pixels must be independent');
  if (go && Buffer.compare(want, Buffer.from(go.rgba(i, m).buffer))) throw new Error(`WASM differs: image ${i} mode ${m}`);
  // Files with a colour space also have converted pixels, from the Go library.
  if (file.space) {
    const srgb = readFileSync(`${raw}/${i}.${m}.srgb`);
    if (file.rgba(i, m).some((v, k) => Math.abs(v - srgb[k]) > 1)) throw new Error(`sRGB differs: image ${i} mode ${m}`);
    if (!Buffer.compare(want, srgb)) throw new Error('the test colours do not need converting');
  }
  checked++;
}));
if (go) {
  const other = globalThis.pairDecode(bytes);
  const saved = go.rgba;
  go.close();
  go.close();
  assert(go.size(0) instanceof Error);
  assert(saved(0, 0) instanceof Error);
  assert.deepEqual(other.size(0), file.size(0));
  other.close();
}
// Every damaged byte region must be noticed, here or when the image is used.
for (const at of [5, 20, bytes.length >> 1, bytes.length - 1]) {
  const bad = bytes.slice();
  bad[at] ^= 4;
  let threw = false;
  try { decodePair(bad); } catch { threw = true; }
  if (!threw) throw new Error('damage not noticed');
}

// Extract each image alone over HTTP, with and without range support.
let sent = 0, ranges = true, spans = [];
const server = createServer((q, s) => {
  const m = ranges && /bytes=(\d+)-(\d+)/.exec(q.headers.range || '');
  const body = m ? bytes.subarray(+m[1], +m[2] + 1) : bytes;
  if (m) spans.push([+m[1], +m[1] + body.length]);
  sent += body.length;
  s.writeHead(m ? 206 : 200, m ? { 'Content-Range': `bytes ${m[1]}-${+m[1] + body.length - 1}/${bytes.length}` } : {});
  s.end(body);
});
await new Promise((r) => server.listen(0, '127.0.0.1', r));
const url = `http://127.0.0.1:${server.address().port}/`;
const used = [];
for (ranges of [true, false]) {
  for (let i = 0; i < file.images.length; i++) {
    const m = file.modes.length - 1;
    sent = 0;
    spans = [];
    const f = await openPair(url, { firstBytes: 512 });
    await Promise.all([f.load(i, m), f.load(i, m)]);
    if (Buffer.compare(readFileSync(`${raw}/${i}.${m}.rgba`), Buffer.from(f.rgba(i, m, 'original').buffer))) throw new Error('differs over HTTP: ' + i);
    if (ranges) {
      spans.sort((a, b) => a[0] - b[0]);
      for (let j = 1; j < spans.length; j++) {
        assert(spans[j][0] >= spans[j - 1][1], 'overlapping HTTP ranges');
      }
      used.push(sent);
    } else {
      assert.equal(sent, bytes.length, 'server ignoring ranges should send the file once');
    }
  }
}
server.close();
console.log(path.split('/').pop(), checked, 'images exact; JS decode-all ms', times.join(' '));
console.log(`  file ${bytes.length} bytes; fetched for each image alone: ${used.join(' ')}`);
