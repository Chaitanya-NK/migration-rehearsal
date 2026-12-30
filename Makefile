SHELL := /bin/bash
.DEFAULT_GOAL := help

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
export VERSION
LDFLAGS := -s -w -X github.com/Chaitanya-NK/migration-rehearsal/internal/platform/buildinfo.Version=$(VERSION)
TOOL := go tool -modfile=tools/go.mod
COMPOSE := docker compose -f deploy/compose/compose.dev.yaml
# Runs a command with the secrets from AWS, if REHEARSAL_SECRET_ID is set.
WITH_SECRETS = bin/secrets run --

.PHONY: help setup dev stop reset logs generate fmt lint test test-go build build-go check schema dev-with-secrets bin-secrets aws-login secrets bin-backup backup backups restore jenkins jenkins-secrets jenkins-stop server-secrets server-setup server-trust server-status server-logs server-restore deploy

help: ## Show this list
	@grep -hE '^[a-z-]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-15s %s\n", $$1, $$2}'

setup: ## Install dependencies (run once after cloning)
	go mod tidy
	cd tools && go mod tidy
	pnpm install

dev: bin-secrets ## Start everything, with live reload for the console
	@$(WITH_SECRETS) $(MAKE) --no-print-directory dev-with-secrets

dev-with-secrets:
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
	@$(MAKE) --no-print-directory bin-secrets
	@$(WITH_SECRETS) scripts/schema.sh

bin-secrets:
	@go build -o bin/secrets ./cmd/secrets

aws-login: ## Sign in to your own AWS account, for the secrets
	AWS_CONFIG_FILE="$$REHEARSAL_AWS_CONFIG_FILE" aws sso login --profile "$$REHEARSAL_AWS_PROFILE"

secrets: bin-secrets ## Show the names of the secrets in AWS
	@bin/secrets list

bin-backup:
	@go build -o bin/backup ./cmd/backup

backup: bin-backup ## Save a copy of the local database in S3
	@bin/backup create -- $(COMPOSE) exec -T postgres pg_dump -U rehearsal --format=custom --no-owner rehearsal

backups: bin-backup ## Show the backups in S3
	@bin/backup list

restore: bin-backup ## Go back to a backup: make restore BACKUP=latest
	@$(COMPOSE) up --detach --wait postgres 2>/dev/null
	@scripts/restore.sh "$(or $(BACKUP),latest)"

jenkins: bin-secrets ## Start Jenkins, or apply new settings
	@scripts/jenkins.sh up

jenkins-secrets: bin-secrets ## Type in the secrets of Jenkins
	@scripts/jenkins.sh secrets

jenkins-stop: ## Stop Jenkins and keep its data
	@scripts/jenkins.sh stop

deploy: ## Start a version on the server: make deploy VERSION=v0.1.0
	@scripts/server.sh deploy "$(VERSION)"

server-setup: ## Prepare a new server
	@scripts/server.sh setup

server-secrets: bin-secrets ## Type in the secrets of production
	@scripts/server.sh secrets

server-trust: ## Write down the SSH keys of a new server
	@scripts/server.sh trust

server-status: ## Show what runs on the server, and its backups
	@scripts/server.sh status

server-logs: ## Show the last lines of the logs of the server
	@scripts/server.sh logs

server-restore: ## Go back to a backup on the server: BACKUP=latest
	@scripts/server.sh restore "$(BACKUP)"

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
	go test -race -count=1 -timeout 30m ./...

build: build-go ## Build everything
	pnpm build

build-go: ## Build all programs into bin/
	go build -trimpath -ldflags '$(LDFLAGS)' -o bin/ ./cmd/...

check: lint test build ## Run what CI runs
