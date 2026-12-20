import test from 'node:test';
import assert from 'node:assert/strict';
import { DatabaseSync } from 'node:sqlite';
import { Service, LimitError, search, take } from './search.mjs';
import { workFixtures } from '../../frontend/infrastructure/local/fixtures.ts';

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
    return prompts.length === 1 ? reply([17, 5, 17, -1], true) : reply([17, 17, 8]);
  });
  assert.deepEqual(ids, [workFixtures[16].id]);
  assert.equal(prompts[0].catalog[0].description, undefined);
  assert.deepEqual(prompts[1].details.map(x => x.n), [17, 5]);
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
