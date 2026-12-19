.PHONY: help build run test test-unit test-integration vet fmt swagger db-up db-down migrate seed docker-up docker-down
.DEFAULT_GOAL := help

APP := food-loot-be
TEST_DSN ?= host=127.0.0.1 port=55440 user=foodloot password=test dbname=foodloot_test sslmode=disable

help: ## Show this help
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z_-]+:.*?## / {printf "  %-18s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Build the binary into bin/
	go build -trimpath -o bin/$(APP) ./cmd/api

run: ## Run the API with .env (start the database first: make db-up)
	go run ./cmd/api server

test: ## All tests (integration tests skip without FOODLOOT_TEST_DSN)
	go test -race -count=1 ./...

test-unit: ## Domain rules and architecture checks only, no database
	go test -race -count=1 ./internal/domain ./internal

test-integration: ## Use cases and HTTP API against a scratch PostgreSQL (override TEST_DSN)
	FOODLOOT_TEST_DSN="$(TEST_DSN)" go test -race -count=1 -p 1 ./internal/integration

vet: ## go vet
	go vet ./...

fmt: ## gofmt
	gofmt -s -w .

swagger: ## Regenerate docs/swagger, the API reference, the Postman collection and the tech doc
	swag init -g cmd/api/main.go -o docs/swagger --parseInternal --outputTypes go,json,yaml
	python3 scripts/gen_api_docs.py
	python3 scripts/gen_tech_doc.py

db-up: ## Start only the database container
	docker compose up -d db

db-down: ## Stop the database container
	docker compose stop db

migrate: ## Create or update the schema
	go run ./cmd/api migrate

seed: ## Load the mock catalogue, coupons and demo users (development only)
	go run ./cmd/api seed

docker-up: ## Build and start database and API
	docker compose up -d --build

docker-down: ## Stop everything
	docker compose down
