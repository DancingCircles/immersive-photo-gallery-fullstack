import { DurableObject } from 'cloudflare:workers';
import { Service, LimitError } from './search.mjs';

export class GallerySearch extends DurableObject {
  constructor(ctx, env) {
    super(ctx, env);
    this.service = new Service(ctx.storage.sql, env.DEEPSEEK_API_KEY);
  }
  async lookup(query, ip) {
    try {
      return { ids: await this.service.run(query, ip), status: 200 };
    } catch (e) {
      return { status: e instanceof LimitError ? 429 : 503 };
    }
  }
}

const origin = 'https://dancingcircles.github.io';
const headers = {
  'access-control-allow-origin': origin,
  'access-control-allow-methods': 'POST, OPTIONS',
  'access-control-allow-headers': 'Content-Type',
  'access-control-max-age': '3600',
  'cache-control': 'no-store',
};
export default {
  async fetch(request, env) {
    const fail = status => new Response(null, { status, headers });
    if (new URL(request.url).pathname !== '/search') return fail(404);
    if (request.headers.get('origin') !== origin) return fail(403);
    if (request.method === 'OPTIONS') {
      const preflight = new Headers(headers);
      if (env.RELEASE_SHA && env.DEEPSEEK_API_KEY) preflight.set('x-gallery-release', env.RELEASE_SHA);
      return new Response(null, { status: 204, headers: preflight });
    }
    if (request.method !== 'POST') return fail(405);
    if (!env.DEEPSEEK_API_KEY) return fail(503);
    if (request.headers.get('content-type')?.split(';')[0] !== 'application/json') return fail(415);
    const length = Number(request.headers.get('content-length'));
    if (!length || length > 2048) return fail(413);
    const data = await request.json().catch(() => null);
    const query = typeof data?.query === 'string' ? data.query.trim().replace(/\s+/gu, ' ') : '';
    if (!query || [...query].length > 150) return fail(400);
    const instance = env.SEARCH.get(env.SEARCH.idFromName('gallery'));
    const result = await instance.lookup(query, request.headers.get('CF-Connecting-IP') || 'unknown');
    return result.status === 200 ? Response.json({ ids: result.ids }, { headers }) : fail(result.status);
  },
};
