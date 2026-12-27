SHELL := /bin/bash
.DEFAULT_GOAL := help

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
export VERSION
LDFLAGS := -s -w -X github.com/Chaitanya-NK/migration-rehearsal/internal/platform/buildinfo.Version=$(VERSION)
TOOL := go tool -modfile=tools/go.mod
COMPOSE := docker compose -f deploy/compose/compose.dev.yaml

.PHONY: help setup dev stop reset logs generate fmt lint test test-go build build-go check schema

help: ## Show this list
	@grep -hE '^[a-z-]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

setup: ## Install dependencies (run once after cloning)
	go mod tidy
	cd tools && go mod tidy
	pnpm install

dev: ## Start everything, with live reload for the console
	$(COMPOSE) up --build --detach --remove-orphans
	go build -o bin/worker ./cmd/worker
	@echo "API: http://localhost:$${API_PORT:-18080}"
	@bin/worker & worker=$$!; pnpm dev; kill $$worker 2>/dev/null; wait $$worker || true

stop: ## Stop the services and keep the data
	$(COMPOSE) down

reset: ## Stop the services and delete the local database
	$(COMPOSE) down --volumes

logs: ## Follow the service logs
	$(COMPOSE) logs --follow

schema: ## Write the schema of main, and upload it if REHEARSAL_TOKEN is set
	@scripts/schema.sh

generate: ## Rebuild code from the API contract and the SQL queries
	$(TOOL) oapi-codegen -config api/server.codegen.yaml api/openapi.yaml
	$(TOOL) oapi-codegen -config api/client.codegen.yaml api/openapi.yaml
	$(TOOL) sqlc generate
	pnpm generate

fmt: ## Format all code
	golangci-lint fmt
	pnpm format

lint: ## Check style and architecture rules
	golangci-lint run
	pnpm format:check
	pnpm lint
	pnpm typecheck

test: test-go ## Run all tests
	pnpm test

test-go: ## Run the Go tests (set TEST_DATABASE_URL to include the database)
	go test -race -count=1 ./...

build: build-go ## Build everything
	pnpm build

build-go: ## Build the four programs into bin/
	go build -trimpath -ldflags '$(LDFLAGS)' -o bin/ ./cmd/...

check: lint test build ## Run what CI runs
