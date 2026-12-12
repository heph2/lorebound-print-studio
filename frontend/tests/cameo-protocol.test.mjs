import test from 'node:test';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { validateBrowserCut, identifyCameo, validateCameoTool, cameoPaths, cameoSetup, toSU } from '../src/lib/cameo-protocol.ts';

function plan(change = () => {}) {
  const payload = { schema_version: 1, project_id: 'b6f98125-4501-41c4-86c1-3b91985dac38', revision: 1, cut_sheet: 1, page_width_mm: 210, page_height_mm: 297, registration: false,
    device: { id: 'opaque-origin-device', name: 'CAMEO5', transport: 'ble' },
    settings: { speed: 5, force: 10, depth: 3, passes: 2, tool: 'autoblade', mat: 'cameo_12x12' },
    paths: [[[1, 2], [11, 2], [11, 12], [1, 12], [1, 2]]] };
  change(payload);
  const payload_json = JSON.stringify(payload);
  return { id: 'job-1', session_id: 'session-1', status: 'running', expires_at: new Date(Date.now() + 120000).toISOString(), payload, device: structuredClone(payload.device), payload_json, payload_sha256: createHash('sha256').update(payload_json).digest('hex') };
}
test('validates exact Go JSON bytes rather than reserialization', async () => {
  const job = plan(); job.payload_json = JSON.stringify(job.payload, null, 2);
  job.payload_sha256 = createHash('sha256').update(job.payload_json).digest('hex');
  assert.deepEqual(await validateBrowserCut(job, job.device), job.payload);
  job.payload_json += ' ';
  await assert.rejects(validateBrowserCut(job), /hash/);
});
test('rejects altered preview, different peripheral, missing running ACK and expired job', async () => {
  const job = plan(); job.payload.settings.force++;
  await assert.rejects(validateBrowserCut(job), /preview/);
  await assert.rejects(validateBrowserCut(plan(), { ...job.device, id: 'another' }), /different device/);
  await assert.rejects(validateBrowserCut({ ...plan(), status: 'prepared' }), /running/);
  await assert.rejects(validateBrowserCut({ ...plan(), expires_at: '2000-01-01T00:00:00Z' }), /expired/);
});
test('rejects out-of-bounds, open, malformed and native-collapsed geometry', async () => {
  for (const change of [p => { p.paths[0][1][0] = 211; }, p => { p.paths[0][4] = [2, 2]; }, p => { p.paths[0][1].push(3); }, p => { p.paths = [[[0,0],[0.001,0],[0.001,0.001],[0,0.001],[0,0]]]; }]) await assert.rejects(validateBrowserCut(plan(change)));
  const nonfinite = plan(p => { p.paths[0][1][0] = Infinity; });
  await assert.rejects(validateBrowserCut(nonfinite));
});
test('enforces holder-1 limits and disallows arbitrary commands or registration fields', async () => {
  for (const change of [p => { p.settings.force = 34; }, p => { p.settings.speed = 11; }, p => { p.settings.passes = 1.5; }, p => { p.settings.tool = 'pen'; }, p => { p.settings.holder = 2; }, p => { p.registration = true; }, p => { p.commands = ['H']; }]) await assert.rejects(validateBrowserCut(plan(change)));
});
test('strict firmware and installed tool identity never infer from advertising', () => {
  assert.equal(identifyCameo('CAMEO 5 ALPHA PLUS V1.02').model, 'Silhouette_Cameo5_Alpha_Plus');
  for (const firmware of ['BLE', '1.02', 'CAMEO 4 V1.02', 'CAMEO 5 V1', 'CAMEO 5 V1.02\x00', 'CAMEO 5 V1.02 extra']) assert.throws(() => identifyCameo(firmware));
  validateCameoTool('2,0', 'autoblade'); validateCameoTool('7,0', 'pen');
  for (const response of ['0,0', '255,0', '7,0', '2', '2,0,0', '2,999']) assert.throws(() => validateCameoTool(response, 'autoblade'));
});
test('all passes preserve top-left coordinates, native rounding and one origin', async () => {
  const payload = await validateBrowserCut(plan());
  const setup = [...cameoSetup(payload)], paths = [...cameoPaths(payload)];
  assert.equal(setup.filter(c => c === 'SO0').length, 1);
  assert.equal(paths.filter(c => c === 'SO0').length, 0);
  assert.deepEqual(paths.slice(0, 5), ['M40,20', 'D40,220', 'D240,220', 'D240,20', 'D40,20']);
  assert.deepEqual(paths.slice(5, 10), paths.slice(0, 5));
  assert.equal(paths.at(-1), 'H');
  assert.equal(toSU(0.025), 0); assert.equal(toSU(0.075), 2);
  assert.ok(!setup.some(c => /^(?:L|FF1$)/.test(c)));
});
test('high blade force cannot become an out-of-range feed speed', async () => {
  const payload = await validateBrowserCut(plan(p => { p.settings.speed = 1; p.settings.force = 33; }));
  const wire = [...cameoSetup(payload)].join('\x03') + '\x03';
  assert.match(wire, /(?:^|\x03)!1,1\x03/);
  assert.match(wire, /(?:^|\x03)FX33,1\x03/);
  assert.doesNotMatch(wire, /(?:^|\x03)!33,/);
  assert.match(wire, /(?:^|\x03)FC18,1,1\x03/);
});
