import type { CutPayload, Device } from './bridge.ts';

// Command semantics: MIT bob-takuya/cameo-cut e09d1412d51dda80dd7e66995333c7d6b5668d17,
// src/gpgl/{commands,protocol}.py and src/device/{bluetooth,cameo}.py.
// Independent wire-fact cross-check only (no GPL implementation copied):
// fablabnbg/inkscape-silhouette bd63aa85efcfdb37e4a62aeb8c2a3b007bcd3025,
// silhouette/Graphtec.py: ASCII ETX replies, ESC NAK tool query, tool IDs 2/7.
export interface BrowserCutPlan {
  id: string; session_id: string; payload_sha256: string; payload_json: string;
  payload: CutPayload | null; device: Device | null; expires_at: string; status: string;
}
export function requireCameo(condition: unknown, message: string): asserts condition {
  if (!condition) throw new Error(message);
}
const record = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);
function keys(v: unknown, expected: string[]): asserts v is Record<string, unknown> {
  requireCameo(record(v) && Object.keys(v).sort().join(',') === expected.sort().join(','), 'Unexpected cut plan fields');
}
export function sameCameoDevice(a: Device | null, b: Device | null): boolean {
  return !!a && !!b && a.id === b.id && a.name === b.name && a.transport === 'ble' && b.transport === 'ble';
}
function validDevice(v: unknown): asserts v is Device {
  keys(v, ['id', 'name', 'transport']);
  requireCameo(v.transport === 'ble' && typeof v.id === 'string' && v.id.length > 0 && v.id.trim() === v.id && typeof v.name === 'string', 'Invalid BLE device');
  for (const text of [v.id, v.name]) requireCameo(new TextEncoder().encode(text).length <= 256 && !/[\u0000-\u001f\u007f-\u009f]/.test(text), 'Invalid BLE identifier');
}
export function identifyCameo(firmware: string): { model: string; firmware: string } {
  requireCameo(firmware.length <= 96 && /^[\x20-\x7e]+$/.test(firmware), 'Invalid firmware response');
  const match = /^CAMEO\s+5(?:\s+(ALPHA(?:\s+PLUS)?|PLUS))?\s+V\d+(?:\.\d+)+\s*$/i.exec(firmware);
  requireCameo(match, 'Unsupported or unverified Cameo 5 firmware');
  const suffix = match[1]?.toUpperCase().replace(/\s+/g, '_');
  return { model: 'Silhouette_Cameo5' + (suffix ? '_' + suffix.split('_').map(s => s[0] + s.slice(1).toLowerCase()).join('_') : ''), firmware: firmware.trim() };
}
export function validateCameoTool(response: string, tool: CutPayload['settings']['tool']): void {
  requireCameo(/^\d{1,3},\d{1,3}$/.test(response), 'Unrecognized tool response');
  const [holder1, holder2] = response.split(',').map(Number);
  requireCameo(holder1 === (tool === 'autoblade' ? 2 : 7) && holder2 <= 255, 'Holder 1 does not positively identify the selected tool');
}
function equalJSON(a: unknown, b: unknown): boolean {
  if (a === b) return true;
  if (Array.isArray(a) && Array.isArray(b)) return a.length === b.length && a.every((v, i) => equalJSON(v, b[i]));
  if (!record(a) || !record(b)) return false;
  const names = Object.keys(a);
  return names.length === Object.keys(b).length && names.every(k => Object.hasOwn(b, k) && equalJSON(a[k], b[k]));
}
export async function validateBrowserCut(job: BrowserCutPlan, device?: Device): Promise<CutPayload> {
  requireCameo(typeof job.id === 'string' && job.id.length > 0 && typeof job.session_id === 'string' && job.session_id.length > 0 && job.status === 'running', 'Cut requires the running server acknowledgement');
  const expiry = Date.parse(job.expires_at);
  requireCameo(Number.isFinite(expiry) && expiry > Date.now(), 'Cut plan expired');
  requireCameo(typeof job.payload_json === 'string' && job.payload_json.length <= 1024 * 1024 && /^[a-f0-9]{64}$/.test(job.payload_sha256), 'Invalid immutable cut payload');
  // Hash exactly the Go-produced UTF-8 bytes, never a reserialized copy.
  const digest = new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(job.payload_json)));
  requireCameo(Array.from(digest, b => b.toString(16).padStart(2, '0')).join('') === job.payload_sha256, 'Cut payload hash mismatch');
  const p: unknown = JSON.parse(job.payload_json);
  keys(p, ['schema_version', 'project_id', 'revision', 'cut_sheet', 'page_width_mm', 'page_height_mm', 'registration', 'device', 'settings', 'paths']);
  requireCameo(equalJSON(p, job.payload), 'Parsed cut payload differs from the preview');
  requireCameo(p.schema_version === 1 && p.page_width_mm === 210 && p.page_height_mm === 297 && p.registration === false, 'Only unregistered A4 cut plans are supported');
  requireCameo(typeof p.project_id === 'string' && /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i.test(p.project_id), 'Invalid project ID');
  requireCameo(Number.isSafeInteger(p.revision) && (p.revision as number) >= 1 && Number.isSafeInteger(p.cut_sheet) && (p.cut_sheet as number) >= 1, 'Invalid saved project revision or sheet');
  validDevice(p.device); validDevice(job.device);
  requireCameo(sameCameoDevice(p.device, job.device) && (!device || sameCameoDevice(p.device, device)), 'Cut targets a different device');
  keys(p.settings, ['speed', 'force', 'depth', 'passes', 'tool', 'mat']);
  const s = p.settings;
  for (const [key, min, max] of [['speed', 1, 10], ['force', 1, 33], ['depth', 0, 10], ['passes', 1, 10]] as const) requireCameo(Number.isInteger(s[key]) && (s[key] as number) >= min && (s[key] as number) <= max, 'Cut setting outside supported limits');
  requireCameo(s.mat === 'cameo_12x12' && (s.tool === 'autoblade' || s.tool === 'pen') && (s.tool !== 'pen' || s.depth === 0), 'Unsupported holder-1 tool or mat');
  requireCameo(Array.isArray(p.paths) && p.paths.length >= 1 && p.paths.length <= 9, 'Cut requires 1..9 closed paths');
  let count = 0;
  for (const path of p.paths) {
    requireCameo(Array.isArray(path) && path.length >= 5 && path.length <= 1024, 'Invalid cut path size');
    count += path.length;
    for (const point of path) requireCameo(Array.isArray(point) && point.length === 2 && point.every(Number.isFinite) && point[0] >= 0 && point[0] <= 210 && point[1] >= 0 && point[1] <= 297, 'Cut coordinates must be finite and inside A4');
    requireCameo(path[0][0] === path[path.length - 1][0] && path[0][1] === path[path.length - 1][1], 'Cut path is not closed');
    const native = new Set(path.map((point: number[]) => point.map(toSU).join(',')));
    requireCameo(native.size >= 3, 'Cut path collapses at native resolution');
  }
  requireCameo(count <= 8192, 'Cut exceeds point limit');
  return p as unknown as CutPayload;
}
// Match Python round() at half units; resolution is 0.05mm. No DXF Y-flip:
// server paths already use top-left A4 coordinates. GPGL serializes Y before X.
export function toSU(mm: number): number {
  const n = mm * 20, floor = Math.floor(n), fraction = n - floor;
  return fraction === 0.5 ? floor + floor % 2 : Math.round(n);
}
export function* cameoSetup(p: CutPayload): Generator<string> {
  // Caller has already homed and waited for physical ready before SO0.
  yield 'FN0'; yield 'SO0'; yield 'PA'; yield 'TG1'; yield 'FW300'; yield 'FY1';
  yield '\\0,0'; yield 'Z5940,4200'; yield 'J1';
  // GP-GL ! is speed and FX is force (Graphtec reference/Commands.md and
  // Graphtec.py agree); CameoCut's builder labels these two inversely.
  yield `!${p.settings.speed},1`; yield `FX${p.settings.force},1`;
  if (p.settings.tool === 'autoblade') yield `TF${p.settings.depth},1`;
  const offset = p.settings.tool === 'pen' ? 0 : 18;
  yield `FC${offset},1,1`; yield 'FE0,1'; yield 'FF0,0,1';
}
export function* cameoPaths(p: CutPayload): Generator<string> {
  // SO0 is intentionally absent: changing the origin per pass causes drift.
  for (let pass = 0; pass < p.settings.passes; pass++) {
    for (const path of p.paths) {
      yield `M${toSU(path[0][1])},${toSU(path[0][0])}`;
      for (let i = 1; i < path.length; i++) yield `D${toSU(path[i][1])},${toSU(path[i][0])}`;
    }
  }
  yield 'H';
}
