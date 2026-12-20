import assert from 'node:assert/strict';
import test from 'node:test';
import { searchStaticGallery } from '../../infrastructure/local/ai-search.ts';
import { workFixtures } from '../../infrastructure/local/fixtures.ts';

void test('static search preserves model order and falls back on upstream errors', async (t) => {
  process.env.NEXT_PUBLIC_SEARCH_URL = 'https://example.invalid/search';
  process.env.NEXT_PUBLIC_STATIC_DEMO = 'true';
  const { signal } = new AbortController();
  const [a, b] = workFixtures;
  const responses = [
    Response.json({ ids: [b.id, a.id, a.id] }),
    Response.json({ ids: ['missing'] }),
    new Response(null, { status: 429 }),
    new Response(null, { status: 503 }),
    Response.json({ ids: [] }),
  ];
  const mock = t.mock.method(globalThis, 'fetch', () => Promise.resolve(responses.shift()));
  const find = () => searchStaticGallery('夕阳', signal);
  assert.deepEqual((await find())?.items.map(work => work.id), [b.id, a.id]);
  assert.equal(await find(), null);
  assert.equal(await find(), null);
  assert.equal(await find(), null);
  assert.deepEqual((await find())?.items, []);
  assert.equal(await searchStaticGallery('云'.repeat(151), signal), null);
  process.env.NEXT_PUBLIC_STATIC_DEMO = 'false';
  assert.equal(await find(), null);
  assert.equal(mock.mock.callCount(), 5);
});
