import test from 'node:test';
import assert from 'node:assert/strict';
import { DatabaseSync } from 'node:sqlite';
import { Service, LimitError, search, take, buildFacets, shortlist } from './search.mjs';
import workFixtures from '../../shared/catalog/index.json' with { type: 'json' };

function setup(send) {
  const db = new DatabaseSync(':memory:');
  const sql = { exec(statement, ...args) {
    const rows = db.prepare(statement).all(...args);
    return { toArray: () => rows };
  }};
  return new Service(sql, 'test', send);
}
function reply(ids, refine = false) {
  return Response.json({ choices: [{ message: { content: JSON.stringify({ ids, refine }) } }] });
}
test('only candidates disclose details; ignores unknown IDs and duplicates', async () => {
  const prompts = [];
  const ids = await search('晨雾中的马', 'test', () => true, async (_, req) => {
    prompts.push(JSON.parse(JSON.parse(req.body).messages[1].content));
    if (prompts.length === 1) return reply([1, 1, -1], true);
    const n = prompts[1].details[0].n;
    return reply([n, n, 999999]);
  });
  assert.deepEqual(ids, [workFixtures[prompts[1].details[0].n - 1].id]);
  assert.ok(!JSON.stringify(prompts[0]).includes('"description"'));
  assert.ok(prompts[1].details.length <= 12);
  assert.ok(prompts[1].details[0].description);
});
test('collapses identical requests, caches hits, and applies per-IP limit', async () => {
  let calls = 0;
  const s = setup(async () => { calls++; return reply([1]); });
  await Promise.all([s.run('叶','ip'), s.run('叶','ip')]);
  await s.run('叶','ip');
  await assert.rejects(s.run('叶','ip'), LimitError);
  await s.run('叶','ip2');
  assert.equal(calls, 1);
});
test('budget is checked before refinement, failed calls are not cached', async () => {
  let calls = 0;
  const s = setup(async () => { calls++; return reply([1], true); });
  for (let i = 0; i < 299; ++i) take(s.sql,'calls',300,86400000);
  await assert.rejects(s.run('意境','ip'), LimitError);
  await assert.rejects(s.run('意境','ip2'), LimitError);
  assert.equal(calls,1);
});
test('invalid model output is rejected and provider errors can be retried', async () => {
  let i = 0;
  const s = setup(async () => [reply([999]),new Response(null,{status:429}),reply([])][i++]);
  await assert.rejects(s.run('q','ip'));
  await assert.rejects(s.run('q','ip'));
  assert.deepEqual(await s.run('q','ip'), []);
});
test('quota windows expire', () => {
  const { sql } = setup();
  assert.equal(take(sql,'k',1,100,1), true);
  assert.equal(take(sql,'k',1,100,2), false);
  assert.equal(take(sql,'k',1,100,101), true);
});

test('large catalogue filters by multiple facets before reading at most 12 details', () => {
  const rows = Array.from({length:200}, (_, i) => ({
    n: i+1, size:[1600,900], author:'A', title:'photo '+i,
    tags:i===199 ? ['雪山','蓝调'] : ['蓝调'],
  }));
  const groups = buildFacets(rows);
  const selected = groups.filter(g => ['雪山','蓝调'].includes(g.label)).map(g => g.n);
  const ids = shortlist(rows, groups, selected, '蓝色的雪山');
  assert.equal(ids.length,12);
  assert.equal(ids[0],200);
  assert.deepEqual(shortlist(rows,groups,[],'不存在的作品'),[]);
});
