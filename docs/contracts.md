# Integration contracts

The handoff is in `lorebound-handoff/`. The runnable first milestone is the hardware-independent import → edit → layout → draft export vertical slice; do not claim verified hardware workflows. Model: `backend/internal/model/model.go`, JSON snake_case, integer micrometres. Go module `github.com/heph2/lorebound-print-studio/backend`, Go 1.25. Pinned dependencies. Frontend Astro static + React + Konva, served same origin by Go. No CDN assets/fonts.

Raster contract: integer `dpi` 72–1200 inclusive; shared `engine.ValidateRaster(Project)` checks saves, preflight and export. Canvas edges are `round(um*dpi/25400)` and their product is capped at 150,000,000 pixels, including rounding; source/resampled images remain capped at 50 MP. Physical geometry and cut paths are DPI-independent. Runtime Docker uses `GOMEMLIMIT=1GiB` within the 2 GiB container limit.

## HTTP
JSON errors `{code,message,field?}`. Successful JSON is the object/array directly (no envelope).
- `GET /api/health` → `{status:"ok",version:"..."}`.
- `GET /api/projects` → Project[]. `POST /api/projects` `{name}` → Project.
- `GET /api/projects/{id}` → Project. `PATCH /api/projects/{id}` accepts **full Project** including revision, optimistic conflict 409; response updated Project. `DELETE` archives.
- `POST /api/projects/{id}/duplicate` → Project.
- `GET /api/assets` → Asset[]. `POST /api/assets` multipart field `files`, supported PNG/JPEG/WebP/TIFF → Asset[]. Content hash is asset ID. `GET /api/assets/{id}` original bytes; `GET /api/assets/{id}/preview` normalized PNG.
- `POST /api/projects/{id}/imports` multipart `files` (images and/or ZIP), query `revision=N` REQUIRED → `{project:Project,assets:Asset[],warnings:string[]}`. ZIP naming `name.front.png`, `name.back.png`, `name.front.white.png`, `name.back.varnish.png`; plain images fronts; natural sort. Repeated distinct filename mappings or unpaired layers error, not guesses. Duplicates by hash reused. Manifest `{cards:[{id?,name?,quantity?,front:{artwork,white?,varnish?},back?:{artwork?,white?,varnish?}}]}` where paths are relative archive names.
- `POST /api/layout` full Project → LayoutResult (not persisted).
- `POST /api/preflight` full Project → Finding[].
- `POST /api/exports` `{project_id,revision,draft:true}` → Job (202), immutable project snapshot. Non-draft refused without physically verified workflow (current milestone always drafts).
- `GET /api/jobs/{id}` → Job. `GET /api/jobs/{id}/events` SSE `data: <Job JSON>`. `POST /api/jobs/{id}/cancel`. `GET /api/jobs/{id}/download` ZIP.
- `GET /api/projects/{id}/backup` ZIP portable project JSON + original assets. `POST /api/restore` multipart `files` backup → Project (new ID).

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
