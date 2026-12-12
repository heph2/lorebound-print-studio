.PHONY: dev build test stop logs
TOOLS_IMAGE := lorebound-print-studio-tools
NODE_IMAGE := node:24-bookworm-slim@sha256:115c0283a4266dd3efe6c0cd3841738842d8fd66fb8b4fd2eebbaee2ff7d27b8

dev:
	docker compose up --build
build:
	docker compose build
test:
	python3 -m unittest discover -s cli/tests
	python3 -m unittest discover -s bridge/tests
	docker build --target toolchain -t $(TOOLS_IMAGE) .
	docker run --rm -v "$(CURDIR):/workspace" -v lorebound-go-cache:/go/pkg/mod -v lorebound-go-build:/root/.cache/go-build $(TOOLS_IMAGE) go test ./...
	docker run --rm --user "$$(id -u):$$(id -g)" -e HOME=/tmp -v "$(CURDIR)/frontend:/workspace" -w /workspace $(NODE_IMAGE) sh -c 'npm ci && node --experimental-strip-types --test tests/cameo-*.test.mjs && npm run check'
stop:
	docker compose down
logs:
	docker compose logs -f studio
