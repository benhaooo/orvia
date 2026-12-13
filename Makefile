# 提交前的检查，和 AGENTS.md「验证」一致：
#   make check   格式、静态检查、生成代码、测试、前端构建
#   make fmt     格式化 Go 和前端代码
#
# 数据库测试需要 ORVIA_TEST_DATABASE_URL，未设置时 go test 会跳过它们，见 AGENTS.md「测试」。

SERVER := apps/server
WEB := pnpm --filter @orvia/web

.PHONY: check check-go check-web fmt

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

fmt:
	cd $(SERVER) && golangci-lint fmt ./...
	$(WEB) fmt
