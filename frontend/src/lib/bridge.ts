import { api } from './api';
export type Transport = 'ble' | 'bluetooth';
export interface Device { id: string; name: string; transport: Transport }
export interface Bridge { id: string; name: string; last_seen: string; online: boolean; armed: boolean; device: Device | null; revoked: boolean }
export interface CutSettings { speed: number; force: number; depth: number; passes: number; tool: 'autoblade' | 'pen'; mat: 'cameo_12x12' }
export interface CutPayload { schema_version: 1; project_id: string; revision: number; cut_sheet: number; page_width_mm: number; page_height_mm: number; registration: false; device: Device; settings: CutSettings; paths: number[][][] }
export type CutStatus = 'prepared' | 'queued' | 'claimed' | 'running' | 'completed' | 'failed' | 'uncertain' | 'cancelled' | 'expired';
export interface CutJob { id: string; bridge_id: string; kind: 'scan' | 'probe' | 'cut'; status: CutStatus; created_at: string; expires_at: string; message: string; payload_sha256: string; payload_json: string; payload: CutPayload | null; device: Device | null; transport?: Transport; result: { devices?: Device[]; model?: string; firmware?: string; status?: string } | null }
export const bridgeURL = (id: string) => '/api/bridges/' + encodeURIComponent(id);
export const cutJobURL = (id: string) => '/api/cut-jobs/' + encodeURIComponent(id);
export const post = <T,>(url: string, body: unknown) => api<T>(url, { method: 'POST', body: JSON.stringify(body) });
export const sameDevice = (a: Device | null, b: Device | null) => !!a && !!b && a.id === b.id && a.transport === b.transport;
