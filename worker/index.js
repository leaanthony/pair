// Cloudflare's static asset server ignores Range headers and sends whole files.
// Safari needs ranges to play video, and PAIR uses them to fetch one picture.
// wrangler.jsonc sends only those files through this Worker.

/** Reads one byte range. Returns null to send the whole file, or false if it is out of bounds. */
export function parseRange(header, size) {
  const m = /^bytes=(\d*)-(\d*)$/.exec(header?.trim() ?? '');
  if (!m || (!m[1] && !m[2])) return null; // absent, malformed, or several ranges
  if (!m[1]) { // the last N bytes
    const n = Number(m[2]);
    return n && size ? [Math.max(0, size - n), size - 1] : false;
  }
  const from = Number(m[1]), to = m[2] ? Number(m[2]) : size - 1;
  if (m[2] && to < from) return null;
  return from < size ? [from, Math.min(to, size - 1)] : false;
}

/** Passes on bytes from..to and stops reading there, so the file is never held in memory. */
export function slice(body, from, to) {
  const reader = body.getReader();
  let at = 0;
  return new ReadableStream({
    async pull(controller) {
      for (;;) {
        const { done, value } = await reader.read();
        if (done) return controller.close();
        const start = at;
        at += value.byteLength;
        if (at <= from) continue;
        controller.enqueue(value.subarray(Math.max(0, from - start), to + 1 - start));
        if (at > to) {
          controller.close();
          await reader.cancel();
        }
        return;
      }
    },
    cancel: reason => reader.cancel(reason),
  });
}

const sizes = new Map(); // ETag to size, for as long as this Worker stays loaded

/** Finds a file's size. The asset service may not give one, so count the bytes without keeping them. */
async function sizeOf(asset, request, env) {
  const given = Number(asset.headers.get('Content-Length'));
  if (given) return given;
  const tag = asset.headers.get('ETag');
  if (sizes.has(tag)) return sizes.get(tag);
  const copy = await env.ASSETS.fetch(new Request(request.url));
  if (copy.status !== 200 || copy.headers.get('ETag') !== tag) {
    await copy.body?.cancel();
    return 0;
  }
  let size = 0;
  const reader = copy.body.getReader();
  for (let part; !(part = await reader.read()).done;) size += part.value.byteLength;
  if (tag) sizes.set(tag, size);
  return size;
}

export default {
  async fetch(request, env) {
    const asset = await env.ASSETS.fetch(request);
    if (asset.status !== 200) return asset;
    const headers = new Headers(asset.headers);
    headers.set('Accept-Ranges', 'bytes');

    const range = request.method === 'GET' && request.headers.get('Range');
    const known = request.headers.get('If-Range');
    if (!range || (known && (known.startsWith('W/') || known !== headers.get('ETag')))) {
      return new Response(asset.body, { headers });
    }
    // Without a size there is no valid Content-Range, so send the whole file.
    const size = await sizeOf(asset, request, env);
    const part = size ? parseRange(range, size) : null;
    if (part === null) return new Response(asset.body, { headers });
    headers.delete('Content-Length');
    if (part === false) {
      await asset.body?.cancel();
      headers.set('Content-Range', `bytes */${size}`);
      return new Response(null, { status: 416, headers });
    }
    const [from, to] = part;
    headers.set('Content-Range', `bytes ${from}-${to}/${size}`);
    headers.set('Content-Length', String(to - from + 1));
    let body = slice(asset.body, from, to);
    // Cloudflare needs this to send Content-Length with a streamed body.
    if (globalThis.FixedLengthStream) body = body.pipeThrough(new FixedLengthStream(to - from + 1));
    return new Response(body, { status: 206, headers });
  },
};
