// Mirrors backend/internal/model/model.go. Geometry is integer micrometres.
export interface Rect { x: number; y: number; width: number; height: number }
export interface Point { x: number; y: number }
export interface Geometry { width: number; height: number; radius: number; bleed: number; safe: number }
// Trim region in oriented original artwork pixels, not micrometres or preview pixels.
export interface SourceCrop { x: number; y: number; width: number; height: number }
export interface Side { artwork: string; white: string; varnish: string; fit: string; bleed_mode: string; source_crop?: SourceCrop; white_mode: string; varnish_mode: string; white_invert: boolean; varnish_invert: boolean }
export interface Card { id: string; name: string; quantity: number; front: Side; back: Side }
export interface Profile { id: string; name: string; version: number; page_width: number; page_height: number; margin: number; gap: number; exclusions: Rect[]; verified: boolean; reference_asset: string; notes: string; registration?: string; jig?: string }
export interface Project { id: string; name: string; revision: number; archived: boolean; created_at: string; updated_at: string; default_back: string; geometry: Geometry; profile: Profile; dpi: number; flip: string; front_offset: Point; back_offset: Point; cards: Card[] }
export interface Asset { id: string; name: string; mime: string; width: number; height: number; size: number; hash: string }
export interface Placement { card_id: string; copy: number; slot: number; front: Rect; back: Rect; cut_sheet?: number; cut_slot?: number }
export interface Sheet { index: number; placements: Placement[] }
export interface LayoutResult { sheets: Sheet[]; cut_sheets?: Sheet[]; capacity: number; columns: number; rows: number; reason: string }
export interface Finding { code: string; severity: string; message: string; card_id?: string; field?: string }
export interface Job { id: string; project_id: string; revision: number; status: string; progress: number; message: string; error?: string; created_at: string; download_url?: string }
export interface ImportResult { project: Project; assets: Asset[]; warnings: string[] }
export type SideKey = 'front' | 'back';
export type LayerKey = 'artwork' | 'white' | 'varnish';
export const previewURL = (id: string) => '/api/assets/' + encodeURIComponent(id) + '/preview';
export const projectURL = (id: string) => '/api/projects/' + encodeURIComponent(id);
export const clone = <T,>(value: T): T => structuredClone(value);
export const terminal = (job: Job) => ['completed', 'failed', 'cancelled'].includes(job.status);
