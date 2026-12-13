# Lorebound frontend

Astro static site with a client-only React studio and Konva previews. All fonts, scripts and styles are local. Requires Node **22.23.4+** (Node 24 recommended) and npm 9.6.5+.

```sh
npm ci
npm run dev
npm run check
npm run build
```

Development serves the UI on Astro's default port and proxies `/api` to `http://127.0.0.1:8080`. Production serves `dist/` and the Go API from the same origin. `astro preview` alone does not provide the API.

## Workflow

Create/open a project, import supported images or ZIP, and select cards to edit. Text and numeric fields save on blur or Enter; selections save immediately. Edits are serialized full-project PATCH requests with the current revision. Controls lock while saving. Undo/redo submit saved snapshots with the current server revision (50 entries, current session). A revision conflict locks editing until the project is reloaded; no automatic overwrite occurs.

Selecting multiple cards applies quantity, artwork, fit, bleed and side-mask changes to the selected set. Names and keyboard reorder buttons affect the active card. The default back is in Settings; an empty card back inherits it. Uploaded masks automatically select `imported` coverage. Import warnings, including duplicate sources, come from the server.

Sheet pagination, capacity and placements come from `/api/layout`, in integer micrometres. Konva draws backend-normalized source previews at those positions with physical rulers, cut/bleed/safe-area guides, and exclusions. These are **position/source previews**, not browser-rendered final output: generated bleed, grayscale conversion, inversion and final mask compositing run in the backend export engine. Original mask sources are shown without claiming final raster equivalence.

Exported white/varnish channels are white-on-transparent PNGs: alpha is computed coverage, not an opaque grayscale background. Imported coverage may still use luminance×alpha; source previews do not reinterpret an opaque source as transparency. In xTool use White Only / Varnish Only, retaining full-canvas geometry and PNG alpha.

Exports require saved revisions and successful preflight/layout, always send `draft: true`, stream actual job state using SSE, reconnect without launching another job, allow cancellation, and download the server ZIP. The latest job ID is remembered locally. Hardware is explicitly unverified; there is no verification checkbox or proprietary registration-mark generator. Settings accepts integer DPI from 72 through 1200, saves on blur/Enter, and shows rounded canvas pixel dimensions. The backend applies the same 150 MP rounded-canvas cap for saves, preflight and exports. The model supports rectangular source trim in oriented original pixels, rectangular exclusions, uniform margins and measured duplex offsets, not freehand masks, slot locks or affine corrections.

Card Editor exposes optional source trim and native source bleed. Preview translates/scales all channels from that trim using original asset dimensions, not downsampled preview dimensions. Jig settings allow explicit overspray; backend layout rejects footprints outside the fixed canvas or intersecting slots/exclusions. This does not certify physical printing or protect the jig from ink.

Backup downloads contain project data and original assets; restore creates a new project. Locale, Materia palette, sound preference and last-opened project are browser preferences, while project data remains server-authoritative.

The official Lorebound wordmark and symbol are served locally from `public/branding/`, copied byte-for-byte from the Lorebound storefront's current user-provided identity. The monochrome wordmark is displayed in white on the dark Materia interface; the symbol keeps its original colors. Sample card artwork remains geometric demo content, not official catalog artwork.

## Materia UI

The pinned original `@bruceblay/materia-ui@0.1.3` supplies Reactor7, embedded pixel sprites and original menu SFX. `index.astro` imports its stylesheet before `studio.css`; `MateriaExperience` provides upstream Web Audio playback and native-control interaction sounds. Palette and audio controls live in the sidebar. Audio is enabled by default, unlocks on a browser-permitted gesture and can be muted; both preferences survive reload. Six upstream window palettes replace the former light/dark switch. Small-height sidebars scroll to keep preferences reachable.

Artwork and canvas rendering are not themed, and no export format or physical geometry changes. Fonts, sprites and sounds are bundled locally. Code MIT licensing does not clear game assets; Reactor7 separately has a noncommercial CC BY-NC-SA license. The provisional original-asset choice and full notices are documented in the root README and served at `/licenses/materia-ui.txt`.


Verification should cover `npm run check`, `npm run build`, and the integrated API/browser import → edit → layout → export workflow. Hardware testing is separate; automated checks cannot establish printer/cutter compatibility.
