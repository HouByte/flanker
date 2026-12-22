SHELL := /bin/sh

.PHONY: setup fmt fmt-check vet test skills-test frontend-lint frontend-typecheck frontend-test frontend-build openapi-lint openapi-generate openapi-check server check dev build

setup:
	go mod download
	npm --prefix frontend ci
	npm ci

fmt:
	gofmt -w $$(find . -name '*.go' -not -path './frontend/node_modules/*' -not -path './build/*')

fmt-check:
	@files="$$(gofmt -l $$(find . -name '*.go' -not -path './frontend/node_modules/*' -not -path './build/*'))"; \
	if [ -n "$$files" ]; then \
		echo "Go files need formatting:"; \
		echo "$$files"; \
		exit 1; \
	fi

vet:
	go vet ./...

test:
	go test ./...

skills-test:
	./scripts/test-sync-skills.sh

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

check: fmt-check vet test skills-test frontend-lint frontend-typecheck frontend-test frontend-build openapi-lint openapi-check

dev:
	wails dev

build:
	wails build
