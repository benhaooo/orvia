# 构建内嵌 Web 前端的服务端二进制：
#   make            构建 Web 前端及当前平台的二进制（bin/orvia）
#   make linux      构建 Web 前端及 Linux amd64 二进制（bin/orvia-linux-amd64）
#   make test       运行单元测试
#   make generate   修改 queries/ 或数据库迁移后重新生成查询代码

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
