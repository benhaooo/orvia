# 部署

## 组成

| 组件 | 说明 |
| --- | --- |
| `orvia` 二进制 | 内嵌前端的单文件（`make -C apps/server linux` 输出 `apps/server/bin/orvia-linux-amd64`） |
| Postgres ≥ 16 | 存业务数据、任务队列（River）与实时通知（LISTEN/NOTIFY） |
| 模型服务 | OpenAI、Anthropic 或 Gemini 接口之一 |
| 沙箱服务（可选） | E2B 接口（如 CubeSandbox），开启「电脑」时需要；模板构建见 [沙箱模板构建](sandbox-template.md) |
| 飞书应用（可选） | 配置步骤见 [README](../README.md)「飞书应用配置」 |

## 配置与限制

环境变量完整列表见仓库根目录 `.env.example`（程序也读取工作目录 `.env`）。核心变量：

| 变量 | 说明 |
| --- | --- |
| `DATABASE_URL` | Postgres 连接地址 |
| `SECRET_KEY` | 加密凭据与签名链接的密钥（`openssl rand -hex 32` 生成） |
| `PUBLIC_URL` | 员工访问地址（用于 OAuth 回调与卡片链接） |
| `ROLE` | 进程角色：`all`（默认，单机）、`gateway`（接入层，执行迁移）、`worker`（执行 run 与后台任务） |

> **注意：** 正式部署必须设置 `SECRET_KEY`（未设时会使用不安全的开发密钥并打印警告）；设置后不能修改，否则已加密凭据全部无法解密。

- **连接池限制**：Orvia 依赖 Postgres 会话级咨询锁与 `LISTEN`，不要在程序与 Postgres 之间放事务模式连接池（如 PgBouncer transaction 模式）。
- **拆分部署**：`gateway` 与 `worker` 共用同一个 Postgres；仅接入层执行迁移，worker 先启动时会等待迁移完成。
- **内网出站**：服务端会请求管理员填写的模型服务、连接器与身份源地址，内网部署可直接指向内网服务。

## 首次部署

1. 创建 Postgres 数据库和用户。
2. 部署二进制文件和 `.env`，用进程管理工具（如 systemd）托管并配置自动重启。
3. 验证健康检查：`curl <PUBLIC_URL>/healthz`。
4. 获取安装口令（启动日志中的 `setupCode`，或运行 `orvia setup-code`）。
5. 打开 `PUBLIC_URL`，填入安装口令创建初始管理员，再在后台配置模型、飞书、沙箱、连接器与技能。

## 升级

1. 构建新二进制（`make -C apps/server linux`）。
2. 确认无进行中的 run（非 0 时等待结束）：

   ```sql
   select count(*) from runs where status in ('queued', 'running');
   ```

   > **注意：** 进程收到停止信号后最多等待进行中的 run 90 秒，超时直接中止。

3. 备份当前二进制（如改为 `orvia.prev`），替换为新文件后重启（启动时自动执行新迁移）。
4. 检查 `/healthz` 并在网页发送一条测试消息。

## 回滚

> **注意：** 迁移不会自动回退；若新版本包含迁移，先确认旧版本兼容新表结构。

1. 用备份二进制覆盖当前文件。
2. 重启服务。
