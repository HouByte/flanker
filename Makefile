SHELL := /bin/sh

.PHONY: setup fmt fmt-check vet test race skills-test secret-scan release-scripts-test frontend-lint frontend-typecheck frontend-test frontend-build openapi-lint openapi-generate openapi-check server check dev build smoke-server webview-smoke release-check package-server package-macos package-windows package-all package-macos-beta package-windows-beta

setup:
	go mod download
	npm --prefix frontend ci
	npm ci

fmt:
	gofmt -w $$(find . -name '*.go' -not -path './frontend/node_modules/*' -not -path './build/*' -not -path './dist/*')

fmt-check:
	@files="$$(gofmt -l $$(find . -name '*.go' -not -path './frontend/node_modules/*' -not -path './build/*' -not -path './dist/*'))"; \
	if [ -n "$$files" ]; then \
		echo "Go files need formatting:"; \
		echo "$$files"; \
		exit 1; \
	fi

vet:
	go vet ./...

test:
	go test ./...

race:
	go test -race -count=1 ./...

skills-test:
	./scripts/test-sync-skills.sh

secret-scan:
	./scripts/check-secrets.sh

release-scripts-test:
	./scripts/test-release-scripts.sh
	node --test scripts/test-release-artifacts.mjs
	node --test scripts/test-release-pipeline.mjs

frontend-lint:
	npm --prefix frontend run lint

frontend-typecheck:
	npm --prefix frontend run typecheck

frontend-test:
	npm --prefix frontend run test

frontend-build:
	npm --prefix frontend run build

openapi-lint:
	npm run openapi:lint

openapi-generate:
	npm run openapi:generate

openapi-check:
	npm run openapi:check

server:
	go run ./cmd/flanker-server

check: fmt-check vet test skills-test secret-scan release-scripts-test frontend-lint frontend-typecheck frontend-test frontend-build openapi-lint openapi-check

dev:
	wails dev

build:
	wails build

smoke-server:
	./scripts/smoke-server.sh

webview-smoke:
	./scripts/webview-smoke.sh

package-server:
	./scripts/package-release.sh server

package-macos:
	./scripts/package-release.sh macos

package-windows:
	./scripts/package-release.sh windows

package-macos-beta:
	FLANKER_EDITION=beta ./scripts/package-release.sh macos

package-windows-beta:
	FLANKER_EDITION=beta ./scripts/package-release.sh windows

package-all:
	./scripts/package-release.sh all

release-check:
	./scripts/check-release.sh
