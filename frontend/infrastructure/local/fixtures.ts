import type { WorkDetail } from '../../domain/work/work.ts';
import { withPublicPath } from '../../shared/paths/public-path.ts';
import records from '../../../shared/catalog/index.json' with { type: 'json' };
import featured from '../../../shared/catalog/featured.json' with { type: 'json' };

export const dailyFixtureWorkIDs = featured;
export const fixtureSearchTags = Object.fromEntries(records.map(({ id, tags }) => [id, tags]));
export const workFixtures = records.map(({ tags: _tags, thumbnail, image, ...work }) => ({
  ...work,
  thumbnail: { ...thumbnail, src: withPublicPath(thumbnail.src) },
  image: { ...image, src: withPublicPath(image.src) },
}));

type Extra = Omit<WorkDetail, keyof (typeof workFixtures)[number]>;

export async function loadDetails(): Promise<Record<string, Extra>> {
  const { default: details } = await import('../../../shared/catalog/details.json', { with: { type: 'json' } });
  return details;
}

export async function loadDetail(work: (typeof workFixtures)[number]): Promise<WorkDetail> {
  const extra = (await loadDetails())[work.id];
  if (!extra) throw new Error('Catalogue detail missing');
  return { ...work, ...extra };
}
