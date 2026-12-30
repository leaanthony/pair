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
const media = {};
globalThis.matchMedia = query => media[query.match(/dark|reduce/)] = new EventTarget();
globalThis.ImageData = class { constructor(data) { this.data = data; } };
// A canvas counts how often it was drawn. A new width empties it, as in a browser.
class Canvas {
  style = {}; drawn = 0; #width = 0;
  get width() { return this.#width; }
  set width(w) { this.#width = w; this.drawn = 0; }
  get isConnected() { return !!this.parentNode?.isConnected; }
  setAttribute(key, value) { this[key] = String(value); }
  click() { this.onclick(); }
  getContext(type) {
    return type === '2d' ? this.context ??= { canvas: this, putImageData: ({ data }) => { this.drawn++; this.pixels = Buffer.from(data.buffer); }, drawImage() {} } : null;
  }
}
globalThis.document = { baseURI: 'https://example.invalid/', createElement: () => new Canvas() };
// These report nothing by themselves. The tests call report() with what they saw.
class Observer {
  constructor(report) { this.report = report; Observer.all.push(this); }
  static all = [];
  targets = new Set();
  observe(target) { this.targets.add(target); }
  unobserve(target) { this.targets.delete(target); }
}
globalThis.IntersectionObserver = globalThis.ResizeObserver = Observer;
globalThis.devicePixelRatio = 2;
const page = new EventTarget();
globalThis.addEventListener = page.addEventListener.bind(page);
// A clock that stands still until a test calls pass().
let clock = 0, timers = [];
const later = globalThis.setTimeout, settle = () => new Promise(done => later(done));
Object.defineProperty(globalThis, 'performance', { value: { now: () => clock } });
globalThis.setTimeout = (run, ms, ...args) => { timers.push({ at: clock + Math.max(ms, 0), run: () => run(...args) }); };
globalThis.requestAnimationFrame = run => setTimeout(run, 10);
async function pass(ms) {
  const end = clock + ms;
  for (await settle(); ; await settle()) {
    timers.sort((a, b) => a.at - b.at);
    if (!(timers[0]?.at <= end)) break;
    clock = timers[0].at;
    timers.shift().run();
  }
  clock = end;
}
const { decodePair, openPair, PairFile } = await import('./pair.js');
const [near, view, sizes] = Observer.all;
// An observer reports the canvas of an element if it was told to watch that.
const says = (observer, el, isIntersecting) => observer.report([{ target: observer.targets.has(el.canvas) ? el.canvas : el, isIntersecting }]);
const move = (el, isNear) => says(near, el, isNear), look = (el, inView) => says(view, el, inView);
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

test('a picture counts where it is, and not the line of text that it is in', async () => {
  globalThis.fetch = async () => new Response(bytes);
  const el = new Element('in-a-line', { loading: 'lazy' }), watched = () => [near.targets.has(el), near.targets.has(el.canvas)];
  el.connectedCallback();
  assert.deepEqual(watched(), [true, false]);
  move(el, true);
  await settle();
  assert.deepEqual(watched(), [false, true]);
  el.disconnectedCallback();
  assert.deepEqual(watched(), [false, false]);
  el.connectedCallback();
  assert.deepEqual(watched(), [false, true]);
  near.report([{ target: el.canvas, isIntersecting: false }]);
  assert(el.resting);
  el.disconnectedCallback();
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

test('clips are found by the names of images, as in Go', () => {
  for (const { why, names, clips } of JSON.parse(readFileSync(new URL('../testdata/clips.json', import.meta.url)))) {
    const found = names.map((_, i) => PairFile.prototype.clip.call({ images: names }, i)).filter(Boolean);
    assert.deepEqual(found, clips || [], why);
  }
});

// Puts an element with a clip on the page, in view, until the test ends.
function join(t, el) {
  t.after(() => el.disconnectedCallback());
  el.attributeChangedCallback('src');
  el.connectedCallback();
  look(el, true);
  return el;
}
const place = el => el.clip.frames.indexOf(el.picture[2]);

// Two clips of 60 images that each stay for 40 ms, one with a colour table and one without.
for (const kind of ['film', 'film-direct']) {
  const bytes = readFileSync(new URL(`../testdata/${kind}.pair`, import.meta.url)), sent = [];
  const truth = decodePair(bytes), pictures = truth.images.map((_, i) => truth.modes.map((_, m) => Buffer.from(truth.rgba(i, m).buffer)));
  // Which image is shown, as a number, or in another mode as text.
  const shows = ({ canvas }) => {
    const i = pictures.findIndex(modes => modes.some(p => p.equals(canvas.pixels)));
    return pictures[i][0].equals(canvas.pixels) ? i : i + ' dark';
  };
  const decoded = el => el.picture[0].frames.filter(f => f.pix).length;
  const serve = () => {
    sent.length = 0;
    globalThis.fetch = async (_, { headers }) => {
      const [, from, to] = headers.Range.match(/bytes=(\d+)-(\d+)/).map(Number);
      sent.push(from);
      return new Response(bytes.subarray(from, to + 1), { status: 206 });
    };
  };
  const show = async (t, attributes) => {
    serve();
    const el = join(t, new Element(kind, { name: 'demo', ...attributes }));
    await settle();
    return el;
  };

  test(kind + ': a clip plays by itself, again and again', async t => {
    const el = await show(t, { autoplay: '' });
    assert.deepEqual([shows(el), el.canvas.role, el.canvas['aria-pressed'], el.canvas.tabIndex], [0, 'button', 'true', 0]);
    for (let i = 0; i < 150; i++) {
      await pass(39);
      assert.equal(shows(el), i % 60);
      assert(decoded(el) <= 4, `${decoded(el)} images are decoded`);
      await pass(1);
      assert.equal(shows(el), (i + 1) % 60, 'at ' + clock);
    }
    assert(sent.length <= 6, `${sent.length} requests`);
    assert.deepEqual(el.events, ['load']);
    el.disconnectedCallback();
    const { drawn } = el.canvas;
    await pass(100);
    assert.equal(el.canvas.drawn, drawn, 'it must stop with the element');
  });

  test(kind + ': a visitor can play and stop a clip', async t => {
    const el = await show(t), press = key => {
      let kept = true;
      el.canvas.onkeydown({ key, preventDefault() { kept = false; } });
      return kept;
    };
    await pass(1000);
    assert.deepEqual([shows(el), el.canvas['aria-pressed'], el.paused], [0, 'false', true]);
    el.canvas.click();
    await pass(100);
    assert.deepEqual([shows(el), el.canvas['aria-pressed'], el.paused], [2, 'true', false]);
    assert.equal(press(' '), false, 'the page must not scroll');
    await pass(100);
    assert.deepEqual([shows(el), el.canvas['aria-pressed']], [2, 'false']);
    press('Enter');
    await pass(80);
    assert.equal(shows(el), 4);
    assert(press('a'));
    el.canvas.onkeydown({ key: ' ', repeat: true, preventDefault() {} });
    await pass(40);
    assert.equal(shows(el), 5, 'other keys do nothing');
  });

  test(kind + ': seek goes anywhere', async t => {
    const el = await show(t);
    for (const [ms, want] of [[2399, 59], [40, 1], [0, 0], [1999, 49], [1960, 49], [1959, 48], [-5, 0], [1e9, 59], [800, 20]]) {
      el.seek(ms);
      await settle();
      assert.equal(shows(el), want, `at ${ms}`);
      assert(decoded(el) <= 4, `${decoded(el)} images are decoded`);
    }
    el.play();
    await pass(400);
    assert.equal(shows(el), 30);
    el.seek(110); // in the middle of an image
    await pass(9);
    assert.equal(shows(el), 2);
    await pass(1);
    assert.equal(shows(el), 3);
    el.seek(); // not a number, so the start
    await pass(39);
    assert.equal(shows(el), 0);
    await pass(1);
    assert.equal(shows(el), 1);
  });

  test(kind + ': calls before the file is there are remembered', async t => {
    serve();
    const el = new Element(kind, { name: 'demo', isConnected: false });
    el.play();
    el.seek(400);
    el.isConnected = true;
    t.after(() => el.disconnectedCallback());
    el.connectedCallback();
    look(el, true);
    await pass(80);
    assert.equal(shows(el), 12);
  });

  test(kind + ': a new theme keeps the place', async t => {
    const el = await show(t, { autoplay: '' });
    await pass(400);
    media.dark.matches = true;
    media.dark.dispatchEvent(new Event('change'));
    await settle();
    assert.equal(shows(el), '10 dark');
    await pass(80);
    assert.equal(shows(el), '12 dark');
    assert(decoded(el) <= 4, `${decoded(el)} images are decoded`);
    media.dark.matches = false;
    media.dark.dispatchEvent(new Event('change'));
    await pass(2400);
    assert.equal(shows(el), 12);
  });

  test(kind + ': a clip waits while nobody can see it', async t => {
    const el = await show(t, { autoplay: '', loading: 'lazy' });
    move(el, true);
    await pass(200);
    assert.equal(shows(el), 5);
    assert.deepEqual([view.targets.has(el), view.targets.has(el.canvas)], [false, true]);
    look(el, false);
    await pass(1000);
    assert.equal(shows(el), 5);
    look(el, true);
    await pass(80);
    assert.equal(shows(el), 7);
    move(el, false);
    look(el, false);
    await pass(1000);
    assert.deepEqual([el.canvas.drawn, decoded(el)], [0, 0]);
    look(el, true);
    move(el, true);
    await pass(80);
    assert.equal(shows(el), 9);
  });

  test(kind + ': two elements show one clip at different places', async t => {
    const a = await show(t, { autoplay: '' }), b = await show(t, { mode: 'dark' });
    for (let i = 0; i < 40; i++) {
      b.seek(2399 - i * 40);
      await pass(40);
      assert.deepEqual([shows(a), shows(b)], [i + 1, `${59 - i} dark`]);
      assert(decoded(a) <= 8, `${decoded(a)} images are decoded`);
    }
  });

  test(kind + ': an error stops the clip, and it can go on', async t => {
    const el = await show(t), { error } = console, { fetch } = globalThis;
    console.error = () => {};
    globalThis.fetch = async () => new Response('', { status: 500 });
    el.play();
    await pass(4000);
    console.error = error;
    assert.deepEqual([el.events, el.paused, el.canvas['aria-pressed']], [['load', 'error'], true, 'false']);
    globalThis.fetch = fetch;
    assert.equal(shows(el), 0);
    el.play(); // with the next image, as this one had its time
    await pass(400);
    assert.equal(shows(el), 11);
  });
}

test('a clip that plays twice ends, and can start again', async t => {
  // The six dialogs get the names of a clip and of another image.
  const images = ['demo', 'demo@100', 'demo@200', 'demo@300', 'demo@400-500x2', 'other'], { clip } = PairFile.prototype;
  PairFile.prototype.clip = image => clip.call({ images }, image);
  t.after(() => { PairFile.prototype.clip = clip; });
  globalThis.fetch = async () => new Response(bytes);
  const el = join(t, new Element('named', { autoplay: '' }));
  await pass(999);
  assert.deepEqual([place(el), el.paused, el.events], [4, false, ['load']]);
  await pass(1);
  assert.deepEqual([place(el), el.paused, el.canvas['aria-pressed'], el.events], [4, true, 'false', ['load', 'ended']]);
  await pass(5000);
  assert.equal(place(el), 4);
  el.play();
  await pass(250);
  assert.deepEqual([place(el), el.paused], [2, false]);

  // Another picture starts from its own beginning, and a still image is no button.
  const { canvas } = el;
  el.name = 5;
  el.attributeChangedCallback('name');
  await settle();
  assert.deepEqual([el.canvas === canvas, el.canvas.role, el.canvas.tabIndex, el.time], [false, 'img', undefined, 0]);
});

test('a clip does not start by itself if the visitor wants less motion', async t => {
  media.reduce.matches = true;
  t.after(() => { media.reduce.matches = false; });
  const film = readFileSync(new URL('../testdata/film.pair', import.meta.url));
  globalThis.fetch = async () => new Response(film);
  const el = join(t, new Element('calm', { autoplay: '' }));
  await pass(500);
  assert.deepEqual([place(el), el.paused], [0, true]);
  el.canvas.click();
  await pass(80);
  assert.deepEqual([place(el), el.paused], [2, false]);
});
