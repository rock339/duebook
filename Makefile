BIN := bin/server
VERSION := $(shell cat VERSION)
LDFLAGS := -X duebook/internal/api.version=$(VERSION)
ADDR ?= :8080
DB_PATH ?= ./data/ledger.db
API_TOKEN ?= dev-token
WEB_DIR ?= ./web

.PHONY: build run test lint fmt clean

build:
	go build -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/server

run: build
	ADDR=$(ADDR) DB_PATH=$(DB_PATH) API_TOKEN=$(API_TOKEN) WEB_DIR=$(WEB_DIR) ./$(BIN)

test:
	go test ./...

lint:
	golangci-lint run ./...

fmt:
	gofmt -w ./cmd ./internal

clean:
	rm -rf bin data

backup:
	./scripts/backup.sh

drill: build
	./scripts/restore-drill.sh
