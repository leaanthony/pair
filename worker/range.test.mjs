// Run with: node --test worker/range.test.mjs
import assert from 'node:assert/strict';
import test from 'node:test';
import worker, { parseRange, slice } from './index.js';

const file = Uint8Array.from({ length: 100 }, (_, i) => i);
const env = { ASSETS: { fetch: async r => r.url.endsWith('missing')
  ? new Response('no', { status: 404 })
  : new Response(file, { headers: { ETag: '"a"', 'Content-Type': 'video/mp4', 'Content-Length': '100' } }) } };
const get = (headers = {}, path = 'x', method = 'GET') =>
  worker.fetch(new Request('https://example.com/' + path, { headers, method }), env);

test('ranges are parsed', () => {
  assert.deepEqual(parseRange('bytes=0-9', 100), [0, 9]);
  assert.deepEqual(parseRange('bytes=90-', 100), [90, 99]);
  assert.deepEqual(parseRange('bytes=-5', 100), [95, 99]);
  assert.deepEqual(parseRange('bytes=-500', 100), [0, 99]);
  assert.deepEqual(parseRange('bytes=50-999', 100), [50, 99]);
  assert.equal(parseRange('bytes=100-', 100), false);
  assert.equal(parseRange('bytes=-0', 100), false);
  for (const bad of [null, '', 'bytes=-', 'bytes=9-1', 'bytes=0-1,4-5', 'items=0-1']) {
    assert.equal(parseRange(bad, 100), null);
  }
});

test('a range returns exactly those bytes', async () => {
  const r = await get({ Range: 'bytes=10-19' });
  assert.equal(r.status, 206);
  assert.equal(r.headers.get('Content-Range'), 'bytes 10-19/100');
  assert.equal(r.headers.get('Content-Type'), 'video/mp4');
  assert.deepEqual(new Uint8Array(await r.arrayBuffer()), file.slice(10, 20));
});

test('other requests get the whole file', async () => {
  for (const headers of [{}, { Range: 'bytes=0-1,4-5' }, { Range: 'bytes=0-1', 'If-Range': '"old"' },
    { Range: 'bytes=0-1', 'If-Range': 'W/"a"' }]) {
    const r = await get(headers);
    assert.equal(r.status, 200);
    assert.equal(r.headers.get('Accept-Ranges'), 'bytes');
    assert.equal((await r.arrayBuffer()).byteLength, 100);
  }
  assert.equal((await get({ Range: 'bytes=0-1', 'If-Range': '"a"' })).status, 206);
});

test('errors pass through', async () => {
  assert.equal((await get({ Range: 'bytes=0-1' }, 'missing')).status, 404);
  const r = await get({ Range: 'bytes=100-' });
  assert.equal(r.status, 416);
  assert.equal(r.headers.get('Content-Range'), 'bytes */100');
});

test('slicing works across chunks and stops early', async () => {
  for (const size of [1, 7, 10, 100]) {
    for (const [from, to] of [[0, 0], [0, 99], [9, 10], [10, 19], [13, 58], [99, 99]]) {
      let sent = 0, cancelled = false;
      const source = new ReadableStream({
        pull(c) {
          if (sent >= 100) return c.close();
          c.enqueue(file.slice(sent, sent += size));
        },
        cancel() { cancelled = true; },
      }, { highWaterMark: 0 });
      const got = new Uint8Array(await new Response(slice(source, from, to)).arrayBuffer());
      assert.deepEqual(got, file.slice(from, to + 1));
      assert.ok(cancelled);
      assert.ok(sent <= to + size);
    }
  }
});

test('a missing size is counted once', async () => {
  let fetches = 0;
  const bare = { ASSETS: { fetch: async () => {
    fetches++;
    return new Response(file, { headers: { ETag: '"no-size"' } });
  } } };
  for (const expected of [2, 3]) {
    const r = await worker.fetch(new Request('https://example.com/x', { headers: { Range: 'bytes=-5' } }), bare);
    assert.equal(r.status, 206);
    assert.equal(r.headers.get('Content-Range'), 'bytes 95-99/100');
    assert.deepEqual(new Uint8Array(await r.arrayBuffer()), file.slice(95));
    assert.equal(fetches, expected);
  }
});
