import { workFixtures } from './fixtures.ts';
import { summary } from './local-content-repository.ts';

export async function searchStaticGallery(query: string, signal: AbortSignal) {
  const endpoint = process.env.NEXT_PUBLIC_SEARCH_URL;
  if (process.env.NEXT_PUBLIC_STATIC_DEMO !== 'true' || !endpoint || Array.from(query).length > 150) return null;
  try {
    const response = await fetch(endpoint, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ query }),
      signal: AbortSignal.any([signal, AbortSignal.timeout(20000)]),
    });
    if (!response.ok) return null;
    const data: unknown = await response.json();
    if (!data || typeof data !== 'object' || !('ids' in data)) return null;
    const { ids } = data;
    if (!Array.isArray(ids) || ids.length > 12) return null;
    const works = new Map(workFixtures.map(work => [work.id, work]));
    const items = [];
    for (const id of new Set(ids)) {
      const work = works.get(id);
      if (!work) return null;
      items.push(summary(work));
    }
    return { items, hasMore: false, nextCursor: null };
  } catch {
    return null;
  }
}
