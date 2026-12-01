.PHONY: release release-test build generate sqlc-generate templ-generate tailwind-download tailwind-build test security goose-up goose-down goose-status river-up river-down river-status

DB_DSN ?= $(if $(NAKPANEL_DATABASE_URL),$(NAKPANEL_DATABASE_URL),postgres://postgres@localhost:5432/nakpanel?sslmode=disable)
VERSION ?= $(shell cat VERSION 2>/dev/null || echo dev)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS := -X github.com/nakroteck/nakpanel/internal/version.Version=$(VERSION) -X github.com/nakroteck/nakpanel/internal/version.Commit=$(COMMIT)
TAILWIND_VERSION ?= v4.3.5
TAILWIND_BIN ?= bin/tailwindcss

generate: sqlc-generate templ-generate
	@$(MAKE) tailwind-build

sqlc-generate:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.30.0 generate

templ-generate:
	go run github.com/a-h/templ/cmd/templ@v0.3.960 generate

tailwind-download:
	@sh deploy/build/tailwind.sh download "$(TAILWIND_BIN)" "$(TAILWIND_VERSION)"

tailwind-build:
	@sh deploy/build/tailwind.sh build "$(TAILWIND_BIN)" "$(TAILWIND_VERSION)"

build: generate
	mkdir -p bin
	go build -ldflags "$(LDFLAGS)" -o bin/panel ./cmd/panel
	go build -ldflags "$(LDFLAGS)" -o bin/agent ./cmd/agent
	go build -ldflags "$(LDFLAGS)" -o bin/panelctl ./cmd/panelctl

test:
	go test ./...

# Adversarial validation suite (the production gate). Provisions two hostile
# tenants on a throwaway Multipass VM and asserts every attack is blocked;
# exits non-zero if any attack succeeds. Requires Multipass.
security:
	./deploy/multipass/security-verify.sh

goose-up:
	go run github.com/pressly/goose/v3/cmd/goose@v3.24.0 -dir migrations postgres "$(DB_DSN)" up

goose-down:
	go run github.com/pressly/goose/v3/cmd/goose@v3.24.0 -dir migrations postgres "$(DB_DSN)" down

goose-status:
	go run github.com/pressly/goose/v3/cmd/goose@v3.24.0 -dir migrations postgres "$(DB_DSN)" status

river-up:
	go run github.com/riverqueue/river/cmd/river@v0.19.0 migrate-up --line main --database-url "$(DB_DSN)"

river-down:
	go run github.com/riverqueue/river/cmd/river@v0.19.0 migrate-down --line main --database-url "$(DB_DSN)"

river-status:
	go run github.com/riverqueue/river/cmd/river@v0.19.0 migrate-list --line main --database-url "$(DB_DSN)"

# Signed portable release bundles; source-build/migration targets remain available.
release:
	./deploy/release/build.sh $(RELEASE_OUTPUT)

release-test:
	python3 -m unittest discover -s deploy/release -p 'test_*.py' -v
