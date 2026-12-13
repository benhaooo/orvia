# 提交前的检查，和 AGENTS.md「验证」一致：
#   make check     格式、静态检查、生成代码、测试、前端构建
#   make test-db   连上 ORVIA_TEST_DATABASE_URL 跑全部测试，数据库测试不会跳过
#   make fmt       格式化 Go 和前端代码
#
# make check 不连数据库，数据库测试在那里会跳过，见 AGENTS.md「测试」。

SERVER := apps/server
WEB := pnpm --filter @orvia/web

.PHONY: check check-go check-web test-db fmt

check: check-go check-web

check-go:
	cd $(SERVER) && golangci-lint run ./...
	cd $(SERVER) && go tool sqlc compile
	@cd $(SERVER) && go tool sqlc diff || { echo "查询代码与 queries/ 不一致，运行 make -C $(SERVER) generate"; exit 1; }
	cd $(SERVER) && go test ./...

check-web:
	$(WEB) fmt:check
	$(WEB) lint
	$(WEB) build

test-db:
	@test -n "$(ORVIA_TEST_DATABASE_URL)" || { echo "设置 ORVIA_TEST_DATABASE_URL：一个 postgres:// 地址，角色要能建库和删库"; exit 1; }
	cd $(SERVER) && go test -count=1 ./...

fmt:
	cd $(SERVER) && golangci-lint fmt ./...
	$(WEB) fmt
