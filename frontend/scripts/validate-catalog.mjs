import { readFile } from 'node:fs/promises';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { resolve, sep } from 'node:path';
import sharp from 'sharp';

const root = process.argv[2] ? pathToFileURL(resolve(process.argv[2]) + sep) : new URL('../../', import.meta.url);
const base = new URL('shared/catalog/', root);
const [works, details, featured] = await Promise.all(
  ['index', 'details', 'featured'].map(async name => JSON.parse(await readFile(new URL(name + '.json', base), 'utf8'))),
);

const ids = new Set();
function check(condition, message) {
  if (!condition) throw new Error(message);
}
check(Array.isArray(works) && works.length > 0, 'Catalogue is empty');
for (const work of works) {
  const { id, image, thumbnail, tags } = work;
  check(/^[a-z0-9][a-z0-9_-]{0,149}$/i.test(id) && !ids.has(id), 'Invalid or duplicate ID: ' + id);
  ids.add(id);
  check(work.title && work.photographerName && work.category && Number.isFinite(Date.parse(work.publishedAt)),
    'Incomplete work: ' + id);
  check(Array.isArray(tags) && tags.every(tag => typeof tag === 'string' && tag.trim()), 'Invalid tags: ' + id);
  const detail = Object.hasOwn(details, id) && details[id];
  const attribution = detail?.attribution;
  check(detail?.imageAnalysis?.trim() && attribution?.licenseName?.trim() && attribution?.creditLine?.trim(),
    'Missing analysis or attribution: ' + id);
  for (const url of [attribution.sourceUrl, attribution.licenseUrl]) {
    check(new URL(url).protocol === 'https:', 'Invalid attribution URL: ' + id);
  }
  for (const asset of [image, thumbnail]) {
    check(asset && /^\/art\/(?:[\w-]+\/)*[\w-]+\.webp$/i.test(asset.src), 'Invalid asset path: ' + id);
    const assetPath = fileURLToPath(new URL('frontend/public' + asset.src, root));
    const actual = await sharp(assetPath).metadata();
    check(actual.format === 'webp' && actual.width === asset.width && actual.height === asset.height,
      'Invalid asset dimensions or format: ' + asset.src);
  }
}
check(Object.keys(details).length === ids.size, 'Index and detail IDs differ');
check(Array.isArray(featured) && featured.length > 0 && new Set(featured).size === featured.length &&
  featured.every(id => ids.has(id)), 'Invalid featured IDs');
console.log('Validated ' + ids.size + ' works, ' + featured.length + ' featured');
