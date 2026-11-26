.PHONY: run-source run export test cover lint build docker-up docker-down e2e

run-source:
	FAIL_RATE=0.1 go run ./cmd/source-api

run:
	SOURCE_URL=http://localhost:8090 SINK=local LOCAL_DIR=./out go run ./cmd/api

# One-off export to ./out using the CLI (requires `make run-source`).
export:
	SOURCE_URL=http://localhost:8090 SINK=local LOCAL_DIR=./out go run ./cmd/exporter -tenants acme,globex,initech

test:
	go test -race ./...

cover:
	go test -race -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

lint:
	golangci-lint run

build:
	CGO_ENABLED=0 go build -trimpath -o bin/ ./cmd/...

docker-up:
	docker compose up --build

docker-down:
	docker compose down

# Requires `make docker-up` in another terminal.
e2e:
	./scripts/e2e.sh
