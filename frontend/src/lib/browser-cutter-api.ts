import { api } from './api';
import type { CutJob, CutSettings, Device } from './bridge';

export type BrowserCutStatus = 'prepared' | 'running' | 'completed' | 'failed' | 'uncertain' | 'cancelled' | 'expired';
export interface BrowserCutSession { id: string; device: Device; firmware: string; expires_at: string }
export interface BrowserCutJob extends Omit<CutJob, 'bridge_id' | 'kind' | 'status'> { session_id: string; kind: 'cut'; status: BrowserCutStatus }
export interface BrowserCutterCapability { session: BrowserCutSession; token: string }
export interface BrowserCutPreparation { project_id: string; revision: number; cut_sheet: number; settings: CutSettings }
export interface BrowserCutResult { model: string; firmware: string; status: 'ready' }

const sessionURL = (id: string) => '/api/browser-cutter/sessions/' + encodeURIComponent(id);
const jobURL = (id: string) => '/api/browser-cut-jobs/' + encodeURIComponent(id);
const post = <T,>(url: string, body: unknown, capability?: BrowserCutterCapability, signal?: AbortSignal, keepalive = false) => api<T>(url, {
  method: 'POST', body: JSON.stringify(body), signal, keepalive,
  ...(capability ? { headers: { 'X-LBS-Cutter-Session': capability.token } } : {}),
});

// Capabilities belong only to the connecting tab's memory, never URLs or storage.
export const createBrowserCutSession = (device: Device, firmware: string, signal?: AbortSignal) => post<BrowserCutterCapability>('/api/browser-cutter/sessions', { device, firmware }, undefined, signal);
export const closeBrowserCutSession = (capability: BrowserCutterCapability, keepalive = false) => post<void>(sessionURL(capability.session.id) + '/close', {}, capability, undefined, keepalive);
export const prepareBrowserCut = (capability: BrowserCutterCapability, preparation: BrowserCutPreparation, signal?: AbortSignal) => post<BrowserCutJob>(sessionURL(capability.session.id) + '/prepare', preparation, capability, signal);
export const startBrowserCut = (capability: BrowserCutterCapability, id: string, digest: string, signal?: AbortSignal) => post<BrowserCutJob>(jobURL(id) + '/start', { confirm: true, payload_sha256: digest }, capability, signal);
export const reportBrowserCut = (capability: BrowserCutterCapability, id: string, status: 'completed' | 'failed' | 'uncertain', message: string, result: BrowserCutResult | null, signal?: AbortSignal) => post<BrowserCutJob>(jobURL(id) + '/events', { status, message, result }, capability, signal);
export const cancelBrowserCut = (id: string, signal?: AbortSignal) => post<BrowserCutJob>(jobURL(id) + '/cancel', {}, undefined, signal);
export const abandonBrowserCut = (id: string, keepalive = false) => post<BrowserCutJob>(jobURL(id) + '/abandon', {}, undefined, undefined, keepalive);
export const listBrowserCuts = (signal?: AbortSignal) => api<BrowserCutJob[]>('/api/browser-cut-jobs', { signal });
export const getBrowserCut = (id: string, signal?: AbortSignal) => api<BrowserCutJob>(jobURL(id), { signal });
