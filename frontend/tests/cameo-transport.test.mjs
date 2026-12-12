// Deterministic software peripheral only. These tests are NOT hardware proof.
import test from 'node:test';
import assert from 'node:assert/strict';
import { setImmediate as turn } from 'node:timers/promises';
import { createHash } from 'node:crypto';
import { CameoTransport, CAMEO_WRITE, CAMEO_READ, CAMEO_CONTROL } from '../src/lib/cameo-transport.ts';
import { CameoBrowser, withCameoRecoveryLock } from '../src/lib/cameo-browser.ts';
import { reserveBrowserCut, claimBrowserCut, settleBrowserCut, unsettledBrowserCuts } from '../src/lib/cameo-ledger.ts';

function peripheral() {
  const writes = [], commands = [];
  const device = new EventTarget(); device.id = 'selected-opaque-id'; device.name = 'CAMEO5';
  const fixture = { device, writes, commands, handler: null, status: '0', firmware: 'CAMEO 5 V1.02', tool: '2,0', connectedCount: 0, concurrent: 0, maximumConcurrent: 0 };
  const chars = new Map();
  class Characteristic extends EventTarget {
    properties = { write: true, indicate: true };
    async startNotifications() {}
    emit(text) { const bytes = new TextEncoder().encode(text); this.value = new DataView(bytes.buffer); this.dispatchEvent(new Event('characteristicvaluechanged')); }
    async writeValueWithResponse(bytes) {
      writes.push({ uuid: this.uuid, bytes: [...bytes] });
      fixture.concurrent++; fixture.maximumConcurrent = Math.max(fixture.maximumConcurrent, fixture.concurrent);
      try {
        if (fixture.handler) await fixture.handler(this.uuid, bytes);
        if (this.uuid !== CAMEO_WRITE || bytes[0] === 27 && bytes[1] === 4) return;
        const text = new TextDecoder().decode(bytes);
        if (text === 'FG\x03') {
          chars.get(CAMEO_CONTROL).emit('0\x03');
          // Reply fragmentation and response-before-ATT-ACK race.
          chars.get(CAMEO_READ).emit(fixture.firmware.slice(0, 5));
          chars.get(CAMEO_READ).emit(fixture.firmware.slice(5) + '\x03');
        } else if (bytes[0] === 27 && bytes[1] === 5) chars.get(CAMEO_READ).emit(fixture.status + '\x03');
        else if (bytes[0] === 27 && bytes[1] === 21) chars.get(CAMEO_READ).emit(fixture.tool + '\x03');
        else commands.push(text);
      } finally { fixture.concurrent--; }
    }
  }
  for (const uuid of [CAMEO_CONTROL, CAMEO_READ, CAMEO_WRITE]) { const char = new Characteristic(); char.uuid = uuid; chars.set(uuid, char); }
  device.gatt = {
    connected: false,
    async connect() { this.connected = true; fixture.connectedCount++; return this; },
    disconnect() { if (this.connected) { this.connected = false; device.dispatchEvent(new Event('gattserverdisconnected')); } },
    async getPrimaryService() { return { async getCharacteristic(uuid) { return chars.get(uuid); } }; },
  };
  fixture.chars = chars;
  return fixture;
}
async function advance(t, promise) {
  let settled = false, result, failure;
  promise.then(value => { settled = true; result = value; }, error => { settled = true; failure = error; });
  for (let count = 0; count < 2000 && !settled; count++) { await turn(); t.mock.timers.tick(25); }
  assert.ok(settled, 'software operation must reach a bounded result');
  if (failure) throw failure;
  return result;
}
function clock(t) { t.mock.timers.enable({ apis: ['setTimeout'] }); }

test('assembles fragmented query frames without consuming control ready events', async t => {
  clock(t); const fixture = peripheral(); let stopped = 0;
  const transport = new CameoTransport(fixture.device, () => stopped++);
  await advance(t, transport.open());
  assert.equal(await advance(t, transport.query('firmware')), fixture.firmware);
  assert.equal(await advance(t, transport.query('status')), '0');
  assert.equal(fixture.commands.length, 0, 'connect/identify must not send motion');
  transport.close(); assert.equal(stopped, 1);
});
test('chunks acknowledged writes serially and never falls back or replays backpressure', async t => {
  clock(t); const fixture = peripheral(), transport = new CameoTransport(fixture.device, () => {});
  await advance(t, transport.open());
  await advance(t, transport.command('M' + '1'.repeat(60)));
  assert.ok(fixture.writes.every(write => write.bytes.length <= 20));
  assert.equal(fixture.maximumConcurrent, 1);
  let attempted = 0;
  fixture.handler = async uuid => { if (uuid === CAMEO_WRITE) { attempted++; throw new Error('ATT error: 0x0e unlikely error'); } };
  await assert.rejects(advance(t, transport.command('D1,1')), /0x0e/);
  await assert.rejects(transport.command('D2,2'), /poisoned/);
  assert.equal(attempted, 1);
});
test('late accepted writes after timeout cannot restart or continue a motion stream', async t => {
  clock(t); const fixture = peripheral(), transport = new CameoTransport(fixture.device, () => {});
  await advance(t, transport.open());
  const blocked = Promise.withResolvers(); let attempts = 0;
  fixture.handler = async uuid => { if (uuid === CAMEO_WRITE) { attempts++; await blocked.promise; } };
  await assert.rejects(advance(t, transport.command('D' + '1'.repeat(50))), /timed out/);
  blocked.resolve(); await turn();
  await assert.rejects(transport.command('D2,2'), /poisoned/);
  assert.equal(attempts, 1, 'no second chunk or retry after ambiguous timeout');
});
test('disconnect aborts pending reply and prevents future writes', async t => {
  clock(t); const fixture = peripheral(), transport = new CameoTransport(fixture.device, () => {});
  await advance(t, transport.open());
  fixture.handler = async uuid => { if (uuid === CAMEO_WRITE) fixture.device.gatt.disconnect(); };
  await assert.rejects(advance(t, transport.query('status')), /disconnected|poisoned/);
  const count = fixture.writes.length;
  await assert.rejects(transport.command('H'), /poisoned/);
  assert.equal(fixture.writes.length, count);
});
test('unsolicited response streams poison rather than satisfy a later query', async t => {
  clock(t); const fixture = peripheral(), transport = new CameoTransport(fixture.device, () => {});
  await advance(t, transport.open());
  fixture.chars.get(CAMEO_READ).emit('0\x03');
  await assert.rejects(transport.query('status'), /poisoned/);
});
test('oversized fragmented frames poison an active query', async t => {
  clock(t); const fixture = peripheral(), transport = new CameoTransport(fixture.device, () => {});
  await advance(t, transport.open());
  fixture.handler = async uuid => { if (uuid === CAMEO_WRITE) fixture.chars.get(CAMEO_READ).emit('x'.repeat(97)); };
  await assert.rejects(advance(t, transport.query('firmware')), /oversized|poisoned/);
  assert.equal(transport.connected, false);
});
test('unsolicited control-ready cannot complete a solicited physical-ready query', async t => {
  clock(t); const fixture = peripheral(), transport = new CameoTransport(fixture.device, () => {});
  await advance(t, transport.open());
  fixture.chars.get(CAMEO_WRITE).writeValueWithResponse = async () => { fixture.chars.get(CAMEO_CONTROL).emit('0\x03'); };
  await assert.rejects(advance(t, transport.ready()), /timed out/);
  assert.equal(transport.connected, false);
});

// A transaction model, not an IndexedDB API forwarding spy: writes are isolated
// and become durable only at commit; abort discards staged changes. The parent
// browser test additionally exercises REAL IndexedDB and Web Locks in Chrome.
function durableDatabase() {
  const rows = new Map(), queue = []; let active = false, created = false;
  const state = { failCommit: false, block: false };
  function drain() {
    if (active || !queue.length) return;
    active = true;
    const tx = queue.shift(), staged = new Map(rows);
    function step() {
      if (tx.aborted) { active = false; tx.onabort?.(); drain(); return; }
      const op = tx.operations.shift();
      if (op) {
        try { op.request.result = structuredClone(op.run(staged)); op.request.onsuccess?.(); }
        catch (error) { tx.error = error; tx.aborted = true; }
        setImmediate(step); return;
      }
      if (state.failCommit && tx.mode === 'readwrite') { tx.error = new Error('QuotaExceededError'); tx.aborted = true; setImmediate(step); return; }
      if (tx.mode === 'readwrite') { rows.clear(); for (const [id, row] of staged) rows.set(id, row); }
      active = false; tx.oncomplete?.(); drain();
    }
    setImmediate(step);
  }
  const db = {
    close() {}, createObjectStore() {},
    transaction(_store, mode) {
      const tx = { mode, operations: [], aborted: false, abort() { this.aborted = true; }, objectStore() {
        const enqueue = run => { const request = {}; tx.operations.push({ request, run }); return request; };
        return {
          get: id => enqueue(map => map.get(id)), getAll: () => enqueue(map => [...map.values()]),
          add: row => enqueue(map => { if (map.has(row.id)) throw new Error('ConstraintError'); map.set(row.id, row); }),
          put: row => enqueue(map => { map.set(row.id, row); }),
        };
      } };
      queue.push(tx); setImmediate(drain); return tx;
    },
  };
  state.api = { open() { const request = {}; queueMicrotask(() => { request.result = db; if (state.block) { request.onblocked?.(); return; } if (!created) { created = true; request.onupgradeneeded?.(); } request.onsuccess?.(); }); return request; } };
  state.rows = rows;
  return state;
}
function browserEnvironment(t, fixture, database = durableDatabase()) {
  const oldNavigator = Object.getOwnPropertyDescriptor(globalThis, 'navigator');
  const oldSecure = Object.getOwnPropertyDescriptor(globalThis, 'isSecureContext');
  const oldIDB = Object.getOwnPropertyDescriptor(globalThis, 'indexedDB');
  const held = new Set(); let chosen = false;
  Object.defineProperty(globalThis, 'isSecureContext', { configurable: true, value: true });
  Object.defineProperty(globalThis, 'indexedDB', { configurable: true, value: database.api });
  Object.defineProperty(globalThis, 'navigator', { configurable: true, value: {
    bluetooth: { requestDevice() { chosen = true; return Promise.resolve(fixture.device); } },
    locks: { async request(name, _options, callback) { if (held.has(name)) return callback(null); held.add(name); try { return await callback({}); } finally { held.delete(name); } } },
  } });
  t.after(() => {
    for (const [name, descriptor] of [['navigator', oldNavigator], ['isSecureContext', oldSecure], ['indexedDB', oldIDB]]) {
      if (descriptor) Object.defineProperty(globalThis, name, descriptor); else delete globalThis[name];
    }
  });
  return { database, wasChosen: () => chosen };
}
function runningPlan(fixture) {
  const payload = { schema_version: 1, project_id: 'b6f98125-4501-41c4-86c1-3b91985dac38', revision: 1, cut_sheet: 1, page_width_mm: 210, page_height_mm: 297, registration: false,
    device: { id: fixture.device.id, name: fixture.device.name, transport: 'ble' },
    settings: { speed: 5, force: 10, depth: 3, passes: 1, tool: 'autoblade', mat: 'cameo_12x12' },
    paths: [[[1,2],[11,2],[11,12],[1,12],[1,2]]] };
  const payload_json = JSON.stringify(payload);
  return { id: 'cut-1', session_id: 'session-1', status: 'running', expires_at: new Date(Date.now() + 120000).toISOString(), payload, device: payload.device, payload_json, payload_sha256: createHash('sha256').update(payload_json).digest('hex') };
}
test('durable reservations serialize duplicate starts and survive uncertainty and remount', async t => {
  const fixture = peripheral(); browserEnvironment(t, fixture);
  const digest = 'a'.repeat(64);
  const attempts = await Promise.allSettled([reserveBrowserCut('once', digest), reserveBrowserCut('once', digest)]);
  assert.equal(attempts.filter(result => result.status === 'fulfilled').length, 1);
  await claimBrowserCut('once', digest);
  await assert.rejects(claimBrowserCut('once', digest));
  await settleBrowserCut('once', 'uncertain');
  assert.deepEqual(await unsettledBrowserCuts(), [{ id: 'once', digest }]);
  await assert.rejects(reserveBrowserCut('once', digest));
  await settleBrowserCut('once', 'completed');
  assert.deepEqual(await unsettledBrowserCuts(), []);
  await assert.rejects(settleBrowserCut('once', 'uncertain'));
  await assert.rejects(reserveBrowserCut('once', digest));
});
test('quota failure rejects before reservation is usable', async t => {
  const fixture = peripheral(), database = durableDatabase(); database.failCommit = true;
  browserEnvironment(t, fixture, database);
  await assert.rejects(reserveBrowserCut('quota', 'a'.repeat(64)), /Quota/);
  assert.equal(database.rows.size, 0);
});
test('chooser is synchronous and second tab cannot connect or initialize GATT', async t => {
  clock(t); const fixture = peripheral(), environment = browserEnvironment(t, fixture);
  const first = new CameoBrowser(), second = new CameoBrowser(); t.after(() => { first.disconnect(); second.disconnect(); });
  const connecting = first.connect(); assert.equal(environment.wasChosen(), true);
  await advance(t, connecting);
  await assert.rejects(advance(t, second.connect()), /Another LBS tab/);
  assert.equal(fixture.connectedCount, 1);
  assert.equal(fixture.commands.length, 0);
});
test('opening another tab cannot abandon the connected controllers cut job', async t => {
  clock(t); const fixture = peripheral(); browserEnvironment(t, fixture);
  const browser = new CameoBrowser(); t.after(() => browser.disconnect());
  await advance(t, browser.connect());
  let abandoned = false;
  await assert.rejects(withCameoRecoveryLock(async () => { abandoned = true; }), /Another LBS tab/);
  assert.equal(abandoned, false);
  browser.disconnect(); await turn();
  await withCameoRecoveryLock(async () => { abandoned = true; });
  assert.equal(abandoned, true);
});
test('recovery holds controller ownership until reconciliation finishes', async t => {
  clock(t); const fixture = peripheral(); browserEnvironment(t, fixture);
  const browser = new CameoBrowser(); t.after(() => browser.disconnect());
  const finish = Promise.withResolvers(), entered = Promise.withResolvers();
  const recovering = withCameoRecoveryLock(async () => { entered.resolve(); await finish.promise; return 'reconciled'; });
  await entered.promise;
  await assert.rejects(advance(t, browser.connect()), /Another LBS tab/);
  assert.equal(fixture.connectedCount, 0);
  finish.resolve(); assert.equal(await recovering, 'reconciled');
  await advance(t, browser.connect());
  assert.equal(fixture.connectedCount, 1);
});
test('unknown firmware and mismatched installed tool prohibit motion', async t => {
  clock(t); const fixture = peripheral(); browserEnvironment(t, fixture);
  fixture.firmware = 'CAMEO 4 V1.02';
  const rejected = new CameoBrowser(); await assert.rejects(advance(t, rejected.connect()), /Unsupported/);
  assert.equal(fixture.commands.length, 0);
  fixture.firmware = 'CAMEO 5 V1.02'; fixture.tool = '255,0';
  const browser = new CameoBrowser(); t.after(() => browser.disconnect());
  await advance(t, browser.connect()); const job = runningPlan(fixture);
  await reserveBrowserCut(job.id, job.payload_sha256);
  await assert.rejects(advance(t, browser.execute(job)), /Holder 1/);
  assert.equal(fixture.commands.length, 0);
  assert.equal(browser.connected, false);
});
test('no running ACK or durable reservation means zero execute writes', async t => {
  clock(t); const fixture = peripheral(); browserEnvironment(t, fixture);
  const browser = new CameoBrowser(); t.after(() => browser.disconnect()); await advance(t, browser.connect());
  const job = runningPlan(fixture), writes = fixture.writes.length;
  await assert.rejects(advance(t, browser.execute(job)), /reservation/);
  assert.equal(fixture.writes.length, writes);
  await advance(t, browser.connect());
  await assert.rejects(advance(t, browser.execute({ ...job, id: 'prepared', status: 'prepared' })), /running/);
  assert.equal(fixture.commands.length, 0);
});
test('completion requires final physical ready and consumed job cannot execute twice', async t => {
  clock(t); const fixture = peripheral(); browserEnvironment(t, fixture);
  const browser = new CameoBrowser(); t.after(() => browser.disconnect()); await advance(t, browser.connect());
  const job = runningPlan(fixture); await reserveBrowserCut(job.id, job.payload_sha256);
  const result = await advance(t, browser.execute(job));
  assert.equal(result.status, 'ready');
  assert.ok(fixture.commands.includes('D40,220\x03'));
  assert.equal(fixture.commands.filter(command => command === 'SO0\x03').length, 1);
  const count = fixture.writes.length;
  await assert.rejects(browser.execute(job), /already attempted/);
  assert.equal(fixture.writes.length, count);
});
test('unloaded final status is never reported completed and session is poisoned', async t => {
  clock(t); const fixture = peripheral(); browserEnvironment(t, fixture);
  const browser = new CameoBrowser(); await advance(t, browser.connect());
  const job = runningPlan(fixture); await reserveBrowserCut(job.id, job.payload_sha256);
  fixture.handler = async (_uuid, bytes) => { if (new TextDecoder().decode(bytes).startsWith('D')) fixture.status = '2'; };
  await assert.rejects(advance(t, browser.execute(job)), /unloaded/);
  assert.equal(browser.connected, false);
  assert.deepEqual(await unsettledBrowserCuts(), [{ id: job.id, digest: job.payload_sha256 }]);
});
