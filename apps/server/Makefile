# Build the server with the web app inside it.
#   make            web app + binary for this machine (bin/orvia)
#   make linux      the same for Linux amd64 (bin/orvia-linux-amd64)
#   make test       unit tests
#   make generate   regenerate the query code after changing queries/ or a migration

BIN := bin

.PHONY: all web build linux test generate

all: web build

web:
	pnpm --dir ../.. --filter @orvia/web build
	find web/static -mindepth 1 ! -name .gitkeep -delete
	cp -R ../web/dist/. web/static/

build:
	go build -trimpath -o $(BIN)/orvia ./cmd/orvia

linux: web
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BIN)/orvia-linux-amd64 ./cmd/orvia

test:
	go test ./...

generate:
	go tool sqlc generate
