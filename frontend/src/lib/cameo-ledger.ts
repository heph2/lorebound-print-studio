import { requireCameo } from './cameo-protocol.ts';

interface Reservation { id: string; digest: string; outcome: string; time: number }
const pending: Record<string, true | undefined> = { reserved: true, executing: true, uncertain: true };
const terminal: Record<string, true | undefined> = { completed: true, failed: true, cancelled: true, expired: true };
const database = 'lbs-browser-cuts-v1';
async function openLedger(): Promise<IDBDatabase> {
  requireCameo(typeof indexedDB !== 'undefined', 'Durable cut ledger is unavailable');
  const { promise, resolve, reject } = Promise.withResolvers<IDBDatabase>();
  const request = indexedDB.open(database, 1);
  let abandoned = false;
  request.onupgradeneeded = () => { request.result.createObjectStore('cuts', { keyPath: 'id' }); };
  request.onerror = () => reject(request.error ?? new Error('Cannot open durable cut ledger'));
  request.onblocked = () => { abandoned = true; reject(new Error('Cut ledger upgrade is blocked; close other LBS tabs')); };
  request.onsuccess = () => {
    if (abandoned) { request.result.close(); return; }
    request.result.onversionchange = () => request.result.close();
    resolve(request.result);
  };
  return promise;
}
async function changeReservation(id: string, action: (store: IDBObjectStore, existing: Reservation | undefined) => void): Promise<void> {
  const db = await openLedger();
  const { promise, resolve, reject } = Promise.withResolvers<void>();
  try {
    // Strict durability: resolve only at transaction completion, never at the
    // request's success event. Quota/abort must fail BEFORE the server start.
    const transaction = db.transaction('cuts', 'readwrite', { durability: 'strict' });
    let failure: unknown;
    transaction.oncomplete = () => resolve();
    transaction.onabort = () => reject(failure ?? transaction.error ?? new Error('Durable cut reservation aborted'));
    transaction.onerror = () => { failure ??= transaction.error; };
    const store = transaction.objectStore('cuts');
    const request = store.get(id);
    request.onsuccess = () => {
      try { action(store, request.result as Reservation | undefined); }
      catch (error) { failure = error; transaction.abort(); }
    };
    await promise;
  } finally { db.close(); }
}
export async function reserveBrowserCut(jobId: string, digest: string): Promise<void> {
  requireCameo(typeof jobId === 'string' && jobId.length > 0 && jobId.length <= 256 && /^[a-f0-9]{64}$/.test(digest), 'Invalid durable cut reservation');
  await changeReservation(jobId, (store, existing) => {
    requireCameo(!existing, 'This cut job was already attempted; prepare a new job');
    store.add({ id: jobId, digest, outcome: 'reserved', time: Date.now() } satisfies Reservation);
  });
}
// Internal execute gate. Persist BEFORE even verification queries; a refresh,
// second instance or duplicated callback cannot replay a consumed running ACK.
export async function claimBrowserCut(jobId: string, digest: string): Promise<void> {
  await changeReservation(jobId, (store, existing) => {
    requireCameo(existing && existing.digest === digest && existing.outcome === 'reserved', 'Cut lacks an unused durable reservation');
    store.put({ ...existing, outcome: 'executing', time: Date.now() });
  });
}
export async function settleBrowserCut(jobId: string, status: string): Promise<void> {
  requireCameo(status === 'uncertain' || Object.hasOwn(terminal, status), 'Invalid cut ledger outcome');
  await changeReservation(jobId, (store, existing) => {
    requireCameo(existing, 'Cut reservation does not exist');
    requireCameo(Object.hasOwn(pending, existing.outcome) || existing.outcome === status, 'Cut ledger outcome cannot be resurrected');
    store.put({ ...existing, outcome: status, time: Date.now() });
  });
}
export async function unsettledBrowserCuts(): Promise<Array<{ id: string; digest: string }>> {
  const db = await openLedger();
  const { promise, resolve, reject } = Promise.withResolvers<Array<{ id: string; digest: string }>>();
  try {
    const tx = db.transaction('cuts', 'readonly');
    let rows: Reservation[] = [];
    const request = tx.objectStore('cuts').getAll();
    request.onsuccess = () => { rows = request.result as Reservation[]; };
    tx.oncomplete = () => resolve(rows.filter(row => Object.hasOwn(pending, row.outcome)).map(({ id, digest }) => ({ id, digest })));
    tx.onabort = () => reject(tx.error ?? new Error('Cannot read durable cut ledger'));
    tx.onerror = () => reject(tx.error ?? new Error('Cannot read durable cut ledger'));
    return await promise;
  } finally { db.close(); }
}
