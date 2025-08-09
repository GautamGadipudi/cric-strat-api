SHELL := /bin/bash

APP_NAME := cric-strat-api
IMAGE := cricstrat-api:local
TEST_DB_URL ?= postgres://postgres:postgres@localhost:5432/cricstrat_test?sslmode=disable

.PHONY: help
help:
	@echo "Targets:"
	@echo "  build            - Build Go binary"
	@echo "  run              - Run server locally (in-memory)"
	@echo "  docker-build     - Build Docker image"
	@echo "  up               - Start Postgres and API via docker-compose"
	@echo "  down             - Stop and remove containers"
	@echo "  logs             - Tail API logs"
	@echo "  test             - Run tests with coverage summary"
	@echo "  test-html        - Run tests and generate coverage.html"

.PHONY: build
build:
	GO111MODULE=on go build -o bin/$(APP_NAME) ./cmd/server

.PHONY: run
run:
	go run ./cmd/server

.PHONY: docker-build
docker-build:
	docker build -t $(IMAGE) .

.PHONY: up
up:
	docker compose up -d --build

.PHONY: down
down:
	docker compose down -v

.PHONY: logs
logs:
	docker compose logs -f api

.PHONY: test
test:
	TEST_DATABASE_URL=$(TEST_DB_URL) go test -coverpkg=./... -coverprofile=coverage.out ./...
	@echo "\nCoverage summary:"
	@go tool cover -func=coverage.out | tail -n 1

.PHONY: test-html
test-html:
	TEST_DATABASE_URL=$(TEST_DB_URL) go test -coverpkg=./... -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html
	@echo "Generated coverage.html" 