// Run with node --test web/lifecycle.test.mjs. No browser or network needed.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const bytes = readFileSync(new URL('./dialogs.pair', import.meta.url));
const requests = [];
let Element, releases = 0;
globalThis.customElements = { get() {}, define(_, cls) { Element = cls; } };
globalThis.HTMLElement = class {
  isConnected = true;
  constructor(src, attributes) { Object.assign(this, { src }, attributes); this.dataset = {}; this.events = []; }
  getAttribute(key) { return this[key] ?? null; }
  replaceChildren(canvas) { canvas.parentNode = this; }
  dispatchEvent(e) { this.events.push(e.type); }
};
globalThis.matchMedia = () => new EventTarget();
globalThis.ImageData = class {};
// A canvas counts how often it was drawn. A new width empties it, as in a browser.
class Canvas {
  style = {}; drawn = 0; #width = 0;
  get width() { return this.#width; }
  set width(w) { this.#width = w; this.drawn = 0; }
  setAttribute() {}
  getContext(type) {
    return type === '2d' ? this.context ??= { canvas: this, putImageData: () => { this.drawn++; }, drawImage() {} } : null;
  }
}
globalThis.document = { baseURI: 'https://example.invalid/', createElement: () => new Canvas() };
// These report nothing by themselves. The tests call report() with what they saw.
class Observer {
  constructor(report) { this.report = report; Observer.all.push(this); }
  static all = [];
  observe() {}
  unobserve() {}
}
globalThis.IntersectionObserver = globalThis.ResizeObserver = Observer;
globalThis.devicePixelRatio = 2;
const page = new EventTarget();
globalThis.addEventListener = page.addEventListener.bind(page);
const { openPair, PairFile } = await import('./pair.js');
const [near, sizes] = Observer.all;
const move = (target, isIntersecting) => near.report([{ target, isIntersecting }]);
const settle = () => new Promise(done => setTimeout(done));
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

test('an element without a name asks for its whole file at once', async () => {
  const sent = [];
  globalThis.fetch = async (_, { headers }) => { sent.push(headers); return new Response(bytes); };
  const a = new Element('whole'), b = new Element('part', { name: '0' });
  await Promise.all([a.render(), b.render()]);
  assert.deepEqual(sent, [undefined, { Range: 'bytes=0-4095' }]);
  assert.deepEqual([a.events, b.events], [['load'], ['load']]);
});

test('a lazy element waits until it is near, and rests when it is far', async () => {
  let sent = 0;
  globalThis.fetch = async () => { sent++; return new Response(bytes); };
  const el = new Element('lazy', { loading: 'lazy' }), before = releases;
  el.connectedCallback();
  move(el, false);
  await settle();
  assert.equal(sent, 0);

  move(el, true);
  await settle();
  assert.deepEqual([sent, el.events, el.canvas.drawn, releases], [1, ['load'], 1, before]);

  const { width } = el.canvas;
  move(el, false);
  await settle();
  assert.deepEqual([el.canvas.drawn, el.canvas.width, releases], [0, width, before + 1]);
  // A new theme can wait too.
  el.mode = 'dark';
  el.attributeChangedCallback();
  await settle();
  assert.equal(el.canvas.drawn, 0);

  move(el, true);
  await settle();
  assert.deepEqual([sent, el.canvas.drawn], [1, 1], 'the compressed file is still there');
  move(el, false);
  el.isConnected = false;
  el.disconnectedCallback();
  move(el, true);
  await settle();
  assert.equal(sent, 1, 'a late report must not open the file again');
});

test('a far element follows its attributes', async () => {
  let sent = 0;
  globalThis.fetch = async () => { sent++; return new Response(bytes); };
  const el = new Element('old'), before = releases;
  const set = (key, value) => { el[key] = value; el.attributeChangedCallback(); return settle(); };
  el.connectedCallback();
  move(el, false);
  await settle();
  assert.equal(el.canvas.drawn, 1);
  await set('loading', 'lazy');
  assert.deepEqual([el.canvas.drawn, releases], [0, before + 1]);

  await set('src', 'new');
  page.dispatchEvent(new Event('beforeprint'));
  assert.deepEqual([sent, el.canvas.drawn], [1, 0], 'the old image must not be printed');
  move(el, true);
  await settle();
  assert.deepEqual([sent, el.canvas.drawn], [2, 1]);

  // Moved within the page, it keeps its image until the observer says where it is now.
  el.disconnectedCallback();
  el.connectedCallback();
  await settle();
  assert.equal(el.canvas.drawn, 1);
  move(el, false);
  assert.equal(el.canvas.drawn, 0);
});

test('a shared file keeps its pixels while any element is near', async () => {
  globalThis.fetch = async () => new Response(bytes);
  const a = new Element('both', { loading: 'lazy' }), b = new Element('both', { loading: 'lazy' }), before = releases;
  for (const el of [a, b]) { el.connectedCallback(); move(el, true); }
  await settle();
  move(a, false);
  await settle();
  assert.equal(releases, before);
  move(b, false);
  await settle();
  assert.equal(releases, before + 1);
});

test('images that rest are drawn for printing', async () => {
  globalThis.fetch = async () => new Response(bytes);
  const seen = new Element('print', { loading: 'lazy' }), never = new Element('print', { loading: 'lazy' });
  for (const el of [seen, never]) el.connectedCallback();
  move(seen, true);
  await settle();
  move(seen, false);
  page.dispatchEvent(new Event('beforeprint'));
  assert.equal(seen.canvas.drawn, 1);
  assert(!never.canvas);
  page.dispatchEvent(new Event('afterprint'));
  assert.equal(seen.canvas.drawn, 0);
});

test('an image is halved until the browser can show it smoothly', async () => {
  globalThis.fetch = async () => new Response(bytes);
  const el = new Element('small'), steps = [];
  globalThis.OffscreenCanvas = class extends Canvas {
    constructor(w, h) { super(); this.width = w; this.height = h; }
    getContext(type) {
      return type === '2d' ? { drawImage: (_, x, y, ...size) => {
        assert.deepEqual([x, y, ...size], [0, 0, this.width, this.height], 'nothing beside the image');
        steps.push(size);
      } } : null;
    }
  };
  await el.render();
  const { width: w, height: h } = el.canvas;
  // Returns how often the image was drawn, and the sizes it was halved to.
  const show = (width, height) => {
    steps.length = 0;
    const { drawn } = el.canvas;
    sizes.report([{ target: el.canvas, contentRect: { width, height } }]);
    return [el.canvas.drawn - drawn, ...steps];
  };
  // The screen has two pixels for each unit of size.
  assert.deepEqual(show(w / 4, h / 4), [0]);
  assert.deepEqual(show(w / 5, h / 5), [1, [w / 2, h / 2]]);
  assert.deepEqual(show(w / 6, h / 6), [0], 'as before, so it is not drawn again');
  assert.deepEqual(show(w / 16, h / 16), [1, [w / 2, h / 2], [w / 4, h / 4]]);
  assert.deepEqual(show(w / 16, h / 5), [1, [w / 2, h / 2]], 'a cropped image is larger than its box');
  assert.deepEqual(show(0, 0), [0], 'a hidden image stays as it is');
  assert.deepEqual(el.events, ['load']);
  delete globalThis.OffscreenCanvas;
});
