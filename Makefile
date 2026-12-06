GOOSE := $(CURDIR)/.bin/goose
DEFAULT_DATABASE_URL := postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable
PROTO := proto/ledger/v1/ledger.proto
PROTOC ?= protoc
COMPOSE ?= docker compose
GOOSE_TAGS := no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb

.PHONY: tools proto-tools proto deps up down compose-up compose-down logs migrate-up migrate-down run-ledger run-gateway build test integration coverage coverage-integration smoke

deps:
	cd ledger && go mod download
	cd gateway && go mod download

tools:
	GOBIN=$(CURDIR)/.bin go install -tags='$(GOOSE_TAGS)' github.com/pressly/goose/v3/cmd/goose@v3.24.3

proto-tools:
	GOBIN=$(CURDIR)/.bin go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.9
	GOBIN=$(CURDIR)/.bin go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.5.1

proto:
	PATH="$(CURDIR)/.bin:$$PATH" $(PROTOC) -I proto \
		--go_out=ledger --go_opt=paths=source_relative \
		--go-grpc_out=ledger --go-grpc_opt=paths=source_relative $(PROTO)
	PATH="$(CURDIR)/.bin:$$PATH" $(PROTOC) -I proto \
		--go_out=gateway --go_opt=paths=source_relative \
		--go-grpc_out=gateway --go-grpc_opt=paths=source_relative \
		--go_opt=Mledger/v1/ledger.proto=github.com/kodeandr/go_development/gateway/ledger/v1 \
		--go-grpc_opt=Mledger/v1/ledger.proto=github.com/kodeandr/go_development/gateway/ledger/v1 $(PROTO)

up:
	$(COMPOSE) up -d --wait db redis

down: compose-down

compose-up:
	$(COMPOSE) up -d --build --wait --wait-timeout 60

compose-down:
	$(COMPOSE) down

logs:
	$(COMPOSE) logs -f db migrate ledger gateway

migrate-up migrate-down:
	@dsn="$$DATABASE_URL"; \
	if [ -z "$$dsn" ] && [ -f .env ]; then \
		env_values=$$($(COMPOSE) config --environment) || exit $$?; \
		dsn=$$(printf '%s\n' "$$env_values" | sed -n 's/^DATABASE_URL=//p'); \
	fi; \
	"$(GOOSE)" -dir ./ledger/migrations postgres "$${dsn:-$(DEFAULT_DATABASE_URL)}" $(@:migrate-%=%)

run-ledger:
	go run ./ledger/cmd/ledger

run-gateway:
	go run ./gateway

build:
	go build -o .bin/ledger ./ledger/cmd/ledger
	go build -o .bin/gateway ./gateway

test:
	go test -race ./ledger/... ./gateway/...
	go vet ./ledger/... ./gateway/...

integration:
	go test -race -tags=integration -count=1 -v ./ledger/... ./gateway/...

coverage:
	go test -cover -coverprofile=cover.out ./ledger/... ./gateway/...
	go tool cover -func=cover.out
	go tool cover -html=cover.out -o cover.html

coverage-integration:
	go test -race -tags=integration -count=1 -coverpkg=./ledger/...,./gateway/... -coverprofile=cover.out ./ledger/... ./gateway/...
	go tool cover -func=cover.out
	go tool cover -html=cover.out -o cover.html

smoke: build
	python3 ./scripts/smoke.py
