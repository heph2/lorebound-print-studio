# Implementation plan for harness

## M0 — hardware discovery (parallel with scaffold)
- Obtain actual Silhouette Studio A4 Print & Cut reference PDF, settings, mat and edition; test 9-card fit and import scale. Obtain xTool Studio version and verify how independent white/varnish masks can be imported and aligned. Record evidence in docs/hardware.md. If unavailable, implement unverified profiles and generic exports, not fabricated compatibility.
## M1 — foundation
- Monorepo backend/, frontend/, docs/, fixtures/; Go API, SQLite, Astro React, M3 theme, Docker Compose, Makefile, CI. Project CRUD, asset storage, default back. Demo fixtures original geometric artwork only.
## M2 — import and card editor
- Secure ZIP import, naming/manifest mapping, quantities, preview, crop, bleed, side overrides, layer mask tools, undo/redo and autosave. Tests.
## M3 — layout and calibration
- Canonical geometry, registration profile editor/reference import, exclusion polygons, deterministic pagination, duplex transforms, preflight. Calibration target exports. Tests for 3x3 feasible and infeasible profiles.
## M4 — production rendering
- libvips rendering, aligned full-page PNG layers, SVG cut paths, PDF proof, ZIP manifest, job queue/SSE, cancellation. Verify physical size and pixel alignment. Add DXF only if reliable.
## M5 — polish and validation
- Keyboard accessibility, dark mode, localization, project backup, performance tests, docs, sample project. Physical calibration on actual machines; report blockers and measured tolerances. No release label 'production ready' before physical checks.

## Harness instruction
Implement incrementally, keep the application runnable at every milestone. Prioritize a complete import-to-export vertical slice before advanced brushes. Do not substitute a mockup for working features. Make all defaults editable. Do not invent proprietary printer APIs or registration dimensions. Document decisions, assumptions and unresolved issues. Provide commands `docker compose up --build`, `make test`, `make dev`; include screenshots and test results in final handoff. Ask operator for actual reference PDF and machine software version when required, but continue on hardware-independent work.
