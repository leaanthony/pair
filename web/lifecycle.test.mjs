// Run with node --test web/lifecycle.test.mjs. No browser or network needed.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const bytes = readFileSync(new URL('./dialogs.pair', import.meta.url));
const requests = [];
let Element, releases = 0;
globalThis.customElements = { get() {}, define(_, cls) { Element = cls; } };
globalThis.HTMLElement = class {
  constructor(src) { this.src = src; this.dataset = {}; this.events = []; }
  getAttribute(key) { return key === 'src' ? this.src : null; }
  replaceChildren() {}
  dispatchEvent(e) { this.events.push(e.type); }
};
globalThis.matchMedia = () => new EventTarget();
globalThis.ImageData = class {};
globalThis.document = {
  baseURI: 'https://example.invalid/',
  createElement: () => ({
    style: {}, setAttribute() {},
    getContext: type => type === '2d' ? { putImageData() {} } : null
  })
};
const { openPair, PairFile } = await import('./pair.js');
const release = PairFile.prototype.release;
PairFile.prototype.release = function () { releases++; release.call(this); };

test('only connected consumers retain a shared file', async () => {
  globalThis.fetch = async url => { requests.push(url); return new Response(bytes); };
  const a = new Element('one'), b = new Element('one');
  await Promise.all([a.render(), b.render()]);
  assert.equal(requests.length, 1);
  a.src = 'two';
  await a.render();
  await b.render();
  assert.equal(requests.length, 2);
  assert.equal(releases, 0);
  b.disconnectedCallback();
  await Promise.resolve();
  assert.equal(releases, 1);
  a.src = 'one';
  await a.render();
  assert.equal(requests.length, 3, 'released URL should be reopened');
  a.src = null;
  await a.render();
  assert.equal(releases, 3);
});

test('a pending render cannot repaint a disconnected element', async () => {
  let resolve;
  globalThis.fetch = () => new Promise(done => { resolve = done; });
  const el = new Element('pending');
  const ready = el.render();
  el.disconnectedCallback();
  resolve(new Response(bytes));
  await ready;
  assert.deepEqual(el.events, []);
});

test('partial block is checked in full, and a short response can be retried', async () => {
  let attempt = 0;
  globalThis.fetch = async (_, { headers }) => {
    const [, start, end] = headers.Range.match(/bytes=(\d+)-(\d+)/).map(Number);
    if (attempt++ === 0) return new Response(bytes.subarray(0, 4096), { status: 206 });
    assert.equal(start, 4096);
    return new Response(bytes.subarray(start, attempt === 2 ? end : end + 1), { status: 206 });
  };
  const file = await openPair('short');
  await assert.rejects(file.load(0), /range length/);
  await file.load(0);
  assert.equal(attempt, 3);

  const head = Uint8Array.from(bytes.subarray(0, 4096));
  head[4095] ^= 1;
  globalThis.fetch = async (_, { headers }) => {
    const [, start, end] = headers.Range.match(/bytes=(\d+)-(\d+)/).map(Number);
    return new Response(start === 0 ? head : bytes.subarray(start, end + 1), { status: 206 });
  };
  const damaged = await openPair('damaged');
  await assert.rejects(damaged.load(0), /checksum/);
});

test('a full response to a later range supplies every remaining block', async () => {
  let count = 0;
  globalThis.fetch = async () => ++count === 1
    ? new Response(bytes.subarray(0, 4096), { status: 206 })
    : new Response(bytes);
  const file = await openPair('fallback');
  await file.load(0);
  await file.load(5);
  assert.equal(count, 2);
});
