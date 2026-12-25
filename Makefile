# 所有开发、构建、测试与检查统一从仓库根目录通过 make 执行：
#   make dev          启动服务端（监听 8790）
#   make dev-web      启动前端开发服务器（http://localhost:5173）
#   make generate     改 queries/ 或迁移后重新生成 sqlc 查询代码
#   make fmt          格式化 Go 和前端代码
#   make test         跑无库单测（可传 PKG=./internal/xxx RUN=TestName）
#   make test-db      连测试库跑测试（开 -race，读 ORVIA_TEST_DATABASE_URL 或 .env.test；同支持 PKG/RUN）
#   make check        提交前全套检查（Go lint/sqlc/单测 + 前端格式/lint/单测/构建）
#   make build        构建内嵌前端的本机二进制（apps/server/bin/orvia）
#   make build-linux  构建 Linux amd64 二进制（apps/server/bin/orvia-linux-amd64）
#   make image        构建正式部署用的镜像（可传 VERSION=v1.2.0，默认 dev）

ifndef ORVIA_TEST_DATABASE_URL
-include .env.test
endif

SERVER := apps/server
WEB := pnpm --filter @orvia/web
PKG ?= ./...
VERSION ?= dev
TEST_FLAGS := $(if $(RUN),-v -run '$(RUN)',)

.PHONY: help dev dev-web generate fmt test test-db check check-go check-web web-embed build build-linux image

help:
	@sed -n 's/^#   //p' $(MAKEFILE_LIST)

dev:
	cd $(SERVER) && go run ./cmd/orvia

dev-web:
	$(WEB) dev

generate:
	cd $(SERVER) && go tool sqlc generate

fmt:
	cd $(SERVER) && golangci-lint fmt ./...
	$(WEB) fmt

test:
	cd $(SERVER) && go test -count=1 $(TEST_FLAGS) $(PKG)

# 地址里有密码：只导出给这一个目标，命令行里也不展开它。
test-db: export ORVIA_TEST_DATABASE_URL := $(ORVIA_TEST_DATABASE_URL)
test-db:
	@test -n "$$ORVIA_TEST_DATABASE_URL" || { echo "设置 ORVIA_TEST_DATABASE_URL，或写进 .env.test：一个 postgres:// 地址，角色要能建库和删库"; exit 1; }
	cd $(SERVER) && go test -race -count=1 $(TEST_FLAGS) $(PKG)

check: check-go check-web

check-go:
	cd $(SERVER) && golangci-lint run ./...
	cd $(SERVER) && go tool sqlc compile
	@cd $(SERVER) && go tool sqlc diff || { echo "查询代码与 queries/ 不一致，运行 make generate"; exit 1; }
	cd $(SERVER) && go test ./...

check-web:
	$(WEB) fmt:check
	$(WEB) lint
	$(WEB) test
	$(WEB) build

web-embed:
	$(WEB) build
	find $(SERVER)/web/static -mindepth 1 ! -name .gitkeep -delete
	cp -R apps/web/dist/. $(SERVER)/web/static/

build: web-embed
	cd $(SERVER) && go build -trimpath -o bin/orvia ./cmd/orvia

build-linux: web-embed
	cd $(SERVER) && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o bin/orvia-linux-amd64 ./cmd/orvia

image: build-linux
	docker build --platform linux/amd64 -t ghcr.io/benhaooo/orvia:$(VERSION) -f deploy/Dockerfile $(SERVER)/bin
