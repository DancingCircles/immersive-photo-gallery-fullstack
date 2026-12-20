import assert from 'node:assert/strict';
import test from 'node:test';
import { ContentError } from '../../application/errors/content-error.ts';
import { getDailyEdit } from '../../application/queries/get-daily-edit.ts';
import { getEditorialDate } from '../../application/queries/get-editorial-date.ts';
import { getWork } from '../../application/queries/get-work.ts';
import { listWorks } from '../../application/queries/list-works.ts';
import type { ContentRepository } from '../../application/ports/content-repository.ts';
import { dailyFixtureWorkIDs, fixtureSearchTags, workFixtures } from '../../infrastructure/local/fixtures.ts';
import { localContentRepository } from '../../infrastructure/local/local-content-repository.ts';

void test('local repository uses stable string ids and paginates with an opaque cursor', async () => {
  const first = await localContentRepository.listWorks({ limit: 5 });
  const second = await localContentRepository.listWorks({
    limit: 5,
    cursor: first.nextCursor ?? undefined,
  });
  assert.equal(first.items.length, 5);
  assert.equal(second.items.length, 5);
  assert.equal(first.items[0].id, workFixtures[0].id);
  assert.notEqual(first.items[0].id, second.items[0].id);
  assert.match(first.nextCursor ?? '', /^offset:/);
});

void test('empty queries return the complete first page', async () => {
  const result = await listWorks(localContentRepository, { limit: 3, query: '   ' });
  assert.equal(result.items.length, 3);
  assert.equal(result.items[0].id, workFixtures[0].id);
});

void test('search is case insensitive across metadata, all tags, and year', async () => {
  const work = workFixtures[0];
  for (const query of [work.title.toUpperCase(), work.photographerName, ...fixtureSearchTags[work.id], work.publishedAt.slice(0, 4)]) {
    const result = await localContentRepository.listWorks({ limit: 60, query });
    assert.ok(result.items.length > 0, query);
  }
});

void test('unknown ids raise WORK_NOT_FOUND', async () => {
  await assert.rejects(() => getWork(localContentRepository, 'missing'), (error: unknown) =>
    error instanceof ContentError && error.code === 'WORK_NOT_FOUND',
  );
});

void test('daily edit contains exactly twelve summary works', async () => {
  const edit = await getDailyEdit(localContentRepository, '2026-09-08');
  assert.equal(edit.date, '2026-09-08');
  assert.equal(edit.works.length, 12);
  assert.deepEqual(edit.works.map((work) => work.id), dailyFixtureWorkIDs);
  for (const work of edit.works) {
    assert.ok(!('image' in work));
    assert.ok(!('artistStatement' in work));
    assert.ok(!('editorialNote' in work));
    assert.ok(!('aiAnalysis' in work));
    assert.ok(!('attribution' in work));
  }
});

void test('editorial date uses the requested timezone', () => {
  const now = new Date('2026-01-01T16:30:00.000Z');
  assert.equal(getEditorialDate(now, 'Asia/Shanghai'), '2026-01-02');
});

void test('repository rejects malformed and out of range cursors and normalizes limits', async () => {
  await assert.rejects(
    () => localContentRepository.listWorks({ limit: 5, cursor: 'not-a-cursor' }),
    (error: unknown) => error instanceof ContentError && error.code === 'INVALID_CURSOR',
  );
  for (const cursor of ['offset:999', 'offset:999999999999999999999999', 'offset:' + workFixtures.length]) {
    await assert.rejects(
      () => localContentRepository.listWorks({ limit: 5, cursor }),
      (error: unknown) => error instanceof ContentError && error.code === 'INVALID_CURSOR',
    );
  }
  const result = await localContentRepository.listWorks({ limit: 0 });
  assert.equal(result.items.length, 1);
});

void test('list query clamps limits and defaults non-finite limits', async () => {
  const received: number[] = [];
  const repository: ContentRepository = {
    async listWorks(input) {
      received.push(input.limit);
      return { items: [], nextCursor: null, hasMore: false };
    },
    async getWork() {
      throw new Error('unused');
    },
    async getDailyEdit() {
      throw new Error('unused');
    },
  };
  await listWorks(repository, { limit: 61 });
  await listWorks(repository, { limit: Number.NaN });
  assert.deepEqual(received, [60, 1]);
});

void test('detail text stays available without matching excluded imagery', async () => {
  const page = await localContentRepository.listWorks({ limit: 1 });
  const card = page.items[0];
  assert.deepEqual(Object.keys(card).sort(), [
    'category', 'id', 'photographerName', 'publishedAt', 'thumbnail', 'title',
  ]);
  const detail = await localContentRepository.getWork(card.id);
  assert.ok(detail.imageAnalysis && detail.promptZh && detail.negativePrompt);
  const positive = await localContentRepository.listWorks({ limit: 60, query: detail.imageAnalysis });
  assert.ok(positive.items.some((item) => item.id === card.id));
  const results = await localContentRepository.listWorks({
    limit: 60, query: detail.negativePrompt,
  });
  assert.ok(!results.items.some((item) => item.id === card.id));
});
