.PHONY: build up down test integration redis-integration coverage coverage-integration smoke proto

build:
	mkdir -p .bin
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o .bin/ ./gateway ./ledger/cmd/ledger ./auth/cmd/auth

up:
	docker compose up -d --build --wait

down:
	docker compose down

test:
	go test -race ./...
	go vet ./...

integration:
	go test -race -tags=integration ./ledger/internal/repository/pg -count=1

redis-integration:
	@docker info >/dev/null 2>&1 || { echo "Start Docker Engine to run the Redis integration test."; exit 1; }
	go test -race -tags=redisintegration -run ^TestRedisOutage$$ -count=1 -timeout=3m ./ledger/internal/cache

coverage:
	go test -race -coverpkg=./auth/...,./gateway/...,./ledger/...,./shared/... -coverprofile=cover.out ./...

coverage-integration:
	go test -race -tags=integration -coverpkg=./auth/...,./gateway/...,./ledger/...,./shared/... -coverprofile=cover.out ./...

smoke:
	python3 ./scripts/smoke.py

proto:
	protoc --go_out=. --go_opt=paths=source_relative --go-grpc_out=. --go-grpc_opt=paths=source_relative api/rpc/cashcraft.proto
