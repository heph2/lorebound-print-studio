# Integration contracts

The handoff is in `lorebound-handoff/`. The runnable first milestone is the hardware-independent import → edit → layout → draft export vertical slice; do not claim verified hardware workflows. Model: `backend/internal/model/model.go`, JSON snake_case, integer micrometres. Go module `github.com/heph2/lorebound-print-studio/backend`, Go 1.25. Pinned dependencies. Frontend Astro static + React + Konva, served same origin by Go. No CDN assets/fonts.

Raster contract: integer `dpi` 72–1200 inclusive; shared `engine.ValidateRaster(Project)` checks saves, preflight and export. Canvas edges are `round(um*dpi/25400)` and their product is capped at 150,000,000 pixels, including rounding; source/resampled images remain capped at 50 MP. Physical geometry and cut paths are DPI-independent. Runtime Docker uses `GOMEMLIMIT=1GiB` within the 2 GiB container limit.

Registration contract: optional `Profile.registration` is an immutable built-in reference ID, not an uploaded path or a hardware certification. Empty means no marks. `silhouette-a4-87c56d0e-v1` requires page dimensions 210016×297011 µm; saves, layout and export reject an unknown reference or mismatched page. Front-only opaque raster patches have fixed page coordinates; white covers their entire rectangle and varnish is zero. Layout reserves their rectangles plus front bleed, independently of artwork offsets; user exclusions still apply to both sides. Studio shaded areas are unknown, never inferred. ZIP `registration/` preserves source PDF, source crops and extraction metadata; `manifest.registration_reference` records provenance while `draft` remains true.

Pre-cut jig contract: optional `Profile.jig` selects `fusion-omni-mini-5-v1`, measured from the operator's Fusion STEP (SHA-256 in the catalog). It is mutually exclusive with registration. Canvas is immutable 324000×107900 µm; cards 63000×88000 µm, bleed zero. Five pockets 63300×88300 µm at X=1250+i×64550, Y=13600; cards seat LEFT/BOTTOM at Y=13900. Origin is the INSERT top-left with circular finger notches at TOP, not a calibrated bed origin. Front/back use the same pocket; cards are flipped individually. Offsets must remain inside each pocket; slots cannot silently disappear.

In jig mode `LayoutResult.sheets` are print batches; `cut_sheets` are separate centered A4 9-up blank layouts (3 mm gaps). Each print placement includes `cut_sheet` (one-based) and `cut_slot` (zero-based; absent zero means slot 0); `slot` is the zero-based jig pocket. Stable card/copy ordering spans cut and print batch boundaries. Print offsets never affect cut geometry.

Jig ZIPs contain `batch-NNN/` six full-canvas PNG channels with DPI metadata, `precut/sheet-NNN.svg` and equivalent closed-contour `.dxf` for Basic Edition, `loading.csv`, `jig/profile.json`, a non-production placement guide and `manifest.jig_profile`. Hashes include all interchange files. Last cut sheets and print batches contain only requested copies, unused pocket pixels remain transparent/zero. Normal sheet exports remain unchanged. No native `.xs`/`.studio3` job or automated loading/channel orchestration is generated. Physical fit, height, ink adhesion/cure and accuracy remain unverified.

Request security: Host and Origin checks apply to every request. Fetch Metadata rejects cross-site requests except safe top-level `GET`/`HEAD` navigations to non-API documents (`Sec-Fetch-Mode: navigate`, `Sec-Fetch-Dest: document`), so external authentication redirects and normal links can open the app. Cross-site API requests, mutations, fetches and embedded frames remain rejected; navigation metadata never authorizes API access.

## HTTP
JSON errors `{code,message,field?}`. Successful JSON is the object/array directly (no envelope).
- `GET /api/health` → `{status:"ok",version:"..."}`.
- `GET /api/projects` → Project[]. `POST /api/projects` `{name}` → Project.
- `GET /api/projects/{id}` → Project. `PATCH /api/projects/{id}` accepts **full Project** including revision, optimistic conflict 409; response updated Project. `DELETE` archives.
- `POST /api/projects/{id}/duplicate` → Project.
- `GET /api/assets` → Asset[]. `POST /api/assets` multipart field `files`, supported PNG/JPEG/WebP/TIFF → Asset[]. Content hash is asset ID. `GET /api/assets/{id}` original bytes; `GET /api/assets/{id}/preview` normalized PNG.
- `GET /api/registration-profiles` → measured reference metadata array: ID/name, physical page, original PDF SHA-256/filename/MediaBox, side, hardware/exclusion verification flags, and `marks:[{file,rect}]`.
- `GET /api/registration-profiles/{id}/{file}` → original `reference.pdf` or a catalog-listed PNG patch. Exact allowlist; arbitrary files, metadata paths and unknown IDs return 404.
- `GET /api/jig-profiles` → measured fixture metadata, five pocket rectangles, fixed canvas/card sizes, stock/recess/insert thickness, source hash and hardware verification flag.
- `POST /api/projects/{id}/imports` multipart `files` (images and/or ZIP), query `revision=N` REQUIRED → `{project:Project,assets:Asset[],warnings:string[]}`. ZIP naming `name.front.png`, `name.back.png`, `name.front.white.png`, `name.back.varnish.png`; plain images fronts; natural sort. Repeated distinct filename mappings or unpaired layers error, not guesses. Duplicates by hash reused. Manifest `{cards:[{id?,name?,quantity?,front:{artwork,white?,varnish?},back?:{artwork?,white?,varnish?}}]}` where paths are relative archive names.
- `POST /api/layout` full Project → LayoutResult (not persisted).
- `POST /api/preflight` full Project → Finding[].
- `POST /api/exports` `{project_id,revision,draft:true}` → Job (202), immutable project snapshot. Non-draft refused without physically verified workflow (current milestone always drafts).
- `GET /api/jobs/{id}` → Job. `GET /api/jobs/{id}/events` SSE `data: <Job JSON>`. `POST /api/jobs/{id}/cancel`. `GET /api/jobs/{id}/download` ZIP.
- `GET /api/projects/{id}/backup` ZIP portable project JSON + original assets. `POST /api/restore` multipart `files` backup → Project (new ID).
- `GET/POST /api/bridges`: list bridges or create `{name}` → `{bridge,token}` (201). Token displayed once, only SHA-256 persisted. `DELETE /api/bridges/{id}` revokes it and cancels undispatched jobs.
- `GET /api/bridges/{id}/jobs`: bounded history. `POST .../scan` `{transport:"ble"|"bluetooth"}` and `POST .../probe` `{device:{id,name,transport}}` enqueue explicit diagnostics (202).
- `POST /api/bridges/{id}/prepare` `{project_id,revision,cut_sheet,device,settings}` → prepared CutJob (201). Saved jig projects only; selected A4 cut sheet, closed XY polylines, no marks. Settings `{speed:1..10,force:1..33,depth:0..10,passes:1..10,tool:"autoblade"|"pen",mat:"cameo_12x12"}`; holder 1, pen depth zero.
- `GET /api/cut-jobs/{id}`, `POST .../confirm` `{payload_sha256,confirm:true}` and `POST .../cancel` `{}`. Confirm queues once, requires matching immutable hash, online armed bridge and unexpired plan (120 seconds). Only prepared/queued jobs can be cancelled; physical controls stop in-flight motion.
- Agent routes require a separately scoped `Authorization: Bearer <bridge-token>`: `POST /api/bridge-agent/poll` `{armed,busy_job,device}` → `{bridge_id,job|null}`, and `POST /api/bridge-agent/jobs/{id}/events` `{status,message,result}`. Agent credentials are rejected on user routes. Existing proxy authentication, Host/Origin checks and Cloudflare Access remain mandatory.
- `GET /api/bridge-agent/jobs/{id}` reads only that bridge's job for crash/terminal-ACK reconciliation. It never redelivers or changes a terminal outcome. Local journals are separated by bridge ID so revocation/re-pairing does not reuse another bridge's pending ledger.

Bridge protocol: SQLite migration 2 stores bridges and immutable jobs. Atomic claim is at-most-once, with no lease/redelivery. Server restart clears arming and marks active jobs uncertain. Client independently validates exact UTF-8 `payload_json` SHA-256, parsed payload, device, geometry/settings and expiry, journals before SDK interaction and requires running ACK before any SDK operation. Completion requires physical `ready`; uncertain motion is never automatically retried. See [operator and installation contract](silhouette-bridge.md).

Browser control is separate from native bridge polling: SQLite migration 3 stores `browser_cut_sessions` and immutable browser cut jobs. Sessions last 15 minutes; token is returned once and kept only in the tab's memory, hash only on server. User authentication and same-origin checks still apply; mutation capability header `X-LBS-Cutter-Session` is not a proxy-auth bypass.

- `POST /api/browser-cutter/sessions` `{device,firmware}` → `{session,token}` (201), session `{id,device,firmware,expires_at}`. Device must be BLE; firmware must identify Cameo 5 family/version, not merely an advertised name. `POST .../sessions/{id}/close` `{}` with capability expires it and marks its active jobs uncertain, not physically stopped.
- `POST /api/browser-cutter/sessions/{id}/prepare` `{project_id,revision,cut_sheet,settings}` with capability → BrowserCutJob (201). Reuses `engine.BuildCutPlan`; fixed A4 closed blank paths, saved jig project only. Job has `session_id` instead of `bridge_id`, exact `payload_json`/SHA256 and 120-second preparation expiry.
- `POST /api/browser-cut-jobs/{id}/start` `{confirm:true,payload_sha256}` with capability atomically changes prepared→running once (202), validating session/current revision/hash/expiry and no other active job. No queue, claim lease or retry. Browser must durably reserve the ID before this request and receive its ACK before machine operations.
- `POST .../{id}/events` `{status,message,result}` with capability advances running→completed/failed/uncertain only. Completion requires `{model,firmware,status:"ready"}`. `POST .../{id}/cancel` `{}` cancels prepared only; `POST .../{id}/abandon` `{}` records active uncertainty after lost tab/capability without resurrecting terminal states. Both remain authenticated user routes.
- `GET /api/browser-cut-jobs` returns newest 50; `GET .../{id}` reads a job. History is shared, but local recovery only reconciles IDs from that browser's durable ledger, never another controller's jobs.

Web Bluetooth uses explicit chooser activation, an exclusive per-origin/profile Web Lock, independent payload validation and serialized bounded GATT writes. IndexedDB stores IDs/hashes/outcomes, never session tokens or auto-resume commands. Disconnect/visibility loss interrupts further sends, not already-buffered physical motion. Restart expires browser sessions and makes running jobs uncertain. Physical tests remain required; [Mac browser workflow](silhouette-browser.md). Native app development is explicitly deferred (HEP-29).

## Go packages (ownership)
Parent owns model, go.mod/go.sum, server, persistence, HTTP API, jobs, deployment and docs.
Engine worker owns `internal/engine/` only, implementing:
`func Layout(p model.Project) (model.LayoutResult,error)`
`func Preflight(p model.Project, assets map[string]model.Asset) []model.Finding`
`func Render(ctx context.Context,p model.Project,assets map[string]model.Asset,assetDir,outputPath string,progress func(float64,string)) error`
`func Preview(path string) ([]byte,error)` normalized sRGB PNG.
Asset filenames on disk exactly hash (no extension). All output full-page and same pixel grid. Use govips libvips for source normalization/resampling; Go image operations permitted for compositing/masks. Pin govips version via report to parent; do not edit go.mod. Runtime calls vips.Startup/Shutdown in main.
Importer worker owns `internal/importer/` only, implementing:
`func Import(ctx context.Context, files []File, store func(name string,data []byte)(model.Asset,error)) (Result,error)`
`type File struct {Name string; Data []byte}`
`type Result struct {Cards []model.Card; Assets []model.Asset; Warnings []string}`
Parent streams/bounds request to 128MiB total. Importer limits expanded data 256MiB, 1000 files, pixel 50MP, rejects symlinks/traversal/nested archives; uses govips metadata for supported inputs if needed. Store callback saves original and returns metadata; UUIDs via github.com/google/uuid. Natural sort, deterministic mapping, manifest validation, no overwrite on ambiguity. Parent persists result transactionally.
Frontend worker owns frontend/ only (including lockfile). Use exact API above and model. All project changes save full project with current revision. On successful response replace local project. Serialize edits/disable controls while saving to avoid races. Exports must wait for saves. Default profiles draft, no verified-mark checkbox. Hardware calibration notes editable but no fake verified status. Main navigation projects/import/cards/sheets/preflight/export/settings; use working controls only. Never fabricate sample metrics. Original geometric sample cards generated server-side via a dedicated `/api/projects/{id}/sample` POST with query revision, response Project (parent implements).

## Verification
Workers do not run build/lint/test/formatters mid-flight; parent runs integrated checks once ready. Add permanent geometry/import/security tests where they catch consumer-visible bugs. Physical validation cannot be replaced by CI. Do not mark hardware acceptance complete.
