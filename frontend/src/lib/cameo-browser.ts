import type { Device } from './bridge.ts';
import type { BrowserCutPlan } from './cameo-protocol.ts';
import { cameoPaths, cameoSetup, identifyCameo, requireCameo, validateBrowserCut, validateCameoTool } from './cameo-protocol.ts';
import type { CameoBluetooth, CameoPeripheral } from './cameo-transport.ts';
import { CAMEO_SERVICE, CameoTransport } from './cameo-transport.ts';
import { claimBrowserCut, settleBrowserCut } from './cameo-ledger.ts';
export { reserveBrowserCut, settleBrowserCut, unsettledBrowserCuts } from './cameo-ledger.ts';
export { validateBrowserCut } from './cameo-protocol.ts';
export type { BrowserCutPlan } from './cameo-protocol.ts';

export interface CameoInfo { device: Device; model: string; firmware: string; status: 'ready' }
export function browserBluetoothSupport(): { supported: boolean; reason: string } {
  if (!globalThis.isSecureContext) return { supported: false, reason: 'Direct Bluetooth requires HTTPS or localhost.' };
  if (typeof navigator === 'undefined' || !('bluetooth' in navigator)) return { supported: false, reason: 'Use desktop Chrome with Web Bluetooth support.' };
  if (typeof indexedDB === 'undefined') return { supported: false, reason: 'IndexedDB is required for the durable no-replay cut ledger.' };
  if (!navigator.locks) return { supported: false, reason: 'Web Locks are required to prevent simultaneous cutter sessions.' };
  return { supported: true, reason: '' };
}
const CAMEO_CONTROLLER_LOCK = 'lbs-cameo-browser';
export async function withCameoRecoveryLock<T>(task: () => Promise<T>): Promise<T> {
  requireCameo(typeof navigator !== 'undefined' && navigator.locks, 'Web Locks are required for safe cut recovery');
  return navigator.locks.request(CAMEO_CONTROLLER_LOCK, { mode: 'exclusive', ifAvailable: true }, async lock => {
    requireCameo(lock, 'Another LBS tab owns the cutter; recovery cannot abandon its active job');
    return await task();
  });
}
export class CameoBrowser {
  private currentInfo: CameoInfo | null = null;
  private transport: CameoTransport | null = null;
  private releaseLock: (() => void) | null = null;
  private connecting = false;
  private executing = false;
  private generation = 0;
  private attempted = new Set<string>();
  private onDisconnect?: () => void;
  constructor(onDisconnect?: () => void) { this.onDisconnect = onDisconnect; }
  // Return a snapshot: UI consumers cannot rewrite the bound device identity.
  get info(): CameoInfo | null { return this.currentInfo ? structuredClone(this.currentInfo) : null; }
  get connected(): boolean { return !!this.currentInfo && !!this.transport?.connected; }
  get busy(): boolean { return this.executing || this.connecting; }
  async connect(): Promise<CameoInfo> {
    requireCameo(!this.busy && !this.connected, 'A cutter operation is already active');
    const support = browserBluetoothSupport(); requireCameo(support.supported, support.reason);
    // MUST stay above the first await: preserve the Connect button's activation.
    const choosing = (navigator as Navigator & { bluetooth: CameoBluetooth }).bluetooth.requestDevice({ filters: [{ namePrefix: 'CAMEO' }], optionalServices: [CAMEO_SERVICE] });
    this.connecting = true;
    const generation = ++this.generation;
    try {
      const peripheral = await choosing;
      requireCameo(generation === this.generation, 'Connection was cancelled');
      requireCameo(peripheral.id && typeof peripheral.name === 'string', 'Selected cutter has no identity');
      await this.acquireLock(peripheral, generation);
      requireCameo(generation === this.generation, 'Connection was cancelled');
      const transport = new CameoTransport(peripheral, () => {
        if (this.transport !== transport) return;
        this.currentInfo = null; this.transport = null;
        this.releaseLock?.(); this.releaseLock = null;
        this.onDisconnect?.();
      });
      this.transport = transport;
      await transport.open();
      const identity = identifyCameo(await transport.query('firmware'));
      requireCameo(await transport.query('status') === '0', 'Cutter must report ready; load the mat manually');
      requireCameo(generation === this.generation && transport.connected, 'Cutter connection was lost');
      this.currentInfo = { device: { id: peripheral.id, name: peripheral.name!, transport: 'ble' }, ...identity, status: 'ready' };
      return structuredClone(this.currentInfo);
    } catch (error) {
      this.transport?.close(); this.releaseLock?.(); this.releaseLock = null; this.currentInfo = null;
      throw error;
    } finally { this.connecting = false; }
  }
  private async acquireLock(peripheral: CameoPeripheral, generation: number): Promise<void> {
    const acquired = Promise.withResolvers<void>();
    const held = Promise.withResolvers<void>();
    // One origin-wide lock, not only a per-device lock. It also guards against
    // two connected machines sharing accidentally reused job/session context.
    const request = navigator.locks.request(CAMEO_CONTROLLER_LOCK, { mode: 'exclusive', ifAvailable: true }, async lock => {
      if (!lock || generation !== this.generation) { acquired.reject(new Error('Another LBS tab owns the cutter, or connection was cancelled')); return; }
      if (!peripheral.gatt) { acquired.reject(new Error('Selected device has no GATT server')); return; }
      this.releaseLock = held.resolve; acquired.resolve();
      await held.promise;
    });
    void request.catch(acquired.reject);
    await acquired.promise;
  }
  disconnect(): void {
    ++this.generation;
    this.transport?.close(); this.transport = null; this.currentInfo = null;
    this.releaseLock?.(); this.releaseLock = null;
  }
  async execute(job: BrowserCutPlan): Promise<{ model: string; firmware: string; status: 'ready' }> {
    requireCameo(!this.busy && this.connected && this.currentInfo && this.transport, 'Connect and verify a ready cutter before cutting');
    requireCameo(!this.attempted.has(job.id), 'This cut job was already attempted');
    const transport = this.transport, info = structuredClone(this.currentInfo);
    // Capture before the first await; never execute a mutable UI-owned object.
    const plan = structuredClone(job);
    this.attempted.add(job.id); this.executing = true;
    const stopWhenHidden = () => { if (typeof document !== 'undefined' && document.visibilityState !== 'visible') this.disconnect(); };
    const stop = () => this.disconnect();
    if (typeof document !== 'undefined') {
      document.addEventListener('visibilitychange', stopWhenHidden);
      document.addEventListener('freeze', stop);
      globalThis.addEventListener('pagehide', stop);
    }
    try {
      if (typeof document !== 'undefined') requireCameo(document.visibilityState === 'visible', 'Keep the cutter tab visible');
      const payload = await validateBrowserCut(plan, info.device);
      await claimBrowserCut(plan.id, plan.payload_sha256);
      requireCameo(this.transport === transport && transport.connected, 'Cutter session was interrupted');
      const identity = identifyCameo(await transport.query('firmware'));
      requireCameo(identity.firmware === info.firmware && identity.model === info.model, 'Physical cutter identity changed');
      validateCameoTool(await transport.query('tool'), payload.settings.tool);
      requireCameo(await transport.query('status') === '0', 'Cutter is not ready; no setup sent');
      requireCameo(Date.parse(plan.expires_at) > Date.now(), 'Cut expired during verification');
      // All origin, tool setup and motion begin only here, after the running
      // server ACK, durable consume, immutable plan and physical verification.
      // Home must physically finish BEFORE SO0 reanchors the origin.
      await transport.command('H'); await transport.ready(120000);
      for (const command of cameoSetup(payload)) await transport.command(command);
      await transport.ready(120000);
      for (const command of cameoPaths(payload)) await transport.command(command);
      await transport.ready();
      // A fresh solicited status, not an ATT ACK or an old control indication.
      requireCameo(await transport.query('status') === '0', 'Final physical ready status was not confirmed');
      return { model: info.model, firmware: info.firmware, status: 'ready' };
    } catch (error) {
      transport.close();
      try { await settleBrowserCut(plan.id, 'uncertain'); } catch { /* executing reservation remains durable for recovery */ }
      throw error;
    } finally {
      this.executing = false;
      if (typeof document !== 'undefined') {
        document.removeEventListener('visibilitychange', stopWhenHidden);
        document.removeEventListener('freeze', stop);
        globalThis.removeEventListener('pagehide', stop);
      }
    }
  }
}
