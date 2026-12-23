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

export default {
  async fetch(request, env) {
    const asset = await env.ASSETS.fetch(request);
    if (asset.status !== 200) return asset;
    const headers = new Headers(asset.headers);
    headers.set('Accept-Ranges', 'bytes');

    const range = request.method === 'GET' && request.headers.get('Range');
    const known = request.headers.get('If-Range');
    if (!range || (known && known !== headers.get('ETag'))) {
      return new Response(asset.body, { headers });
    }
    const body = await asset.arrayBuffer();
    const part = parseRange(range, body.byteLength);
    if (part === null) return new Response(body, { headers });
    headers.delete('Content-Length');
    if (part === false) {
      headers.set('Content-Range', `bytes */${body.byteLength}`);
      return new Response(null, { status: 416, headers });
    }
    const [from, to] = part;
    headers.set('Content-Range', `bytes ${from}-${to}/${body.byteLength}`);
    return new Response(body.slice(from, to + 1), { status: 206, headers });
  },
};
