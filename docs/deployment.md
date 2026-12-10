# 部署

本文说明怎么部署和升级 Orvia。本文不写具体服务器的地址、账号和凭据。

## 组成

| 组件 | 说明 |
| --- | --- |
| `orvia` 程序 | 一个二进制文件，网页已打包在其中。 |
| Postgres | 16 或更新的版本。存业务数据、任务队列、通知。 |
| 模型服务 | OpenAI、Anthropic 或 Gemini 接口之一。 |
| 沙箱服务（可选） | E2B 接口，例如 CubeSandbox。智能体开启电脑时需要。模板构建见[沙箱模板构建](sandbox-template.md)。 |
| 飞书应用（可选） | 配置步骤见仓库根目录 [README](../README.md) 的「飞书应用配置」。 |

## 构建

在 `apps/server` 中运行：

```bash
make linux
```

输出文件是 `apps/server/bin/orvia-linux-amd64`。

## 配置

配置从环境变量读取，变量列表和说明见仓库根目录的 `.env.example`。程序也读取工作目录中的 `.env` 文件。

必须设置的变量：

| 变量 | 说明 |
| --- | --- |
| `DATABASE_URL` | Postgres 连接地址。 |
| `SECRET_KEY` | 加密凭据和签名链接用的密钥。用 `openssl rand -hex 32` 生成。 |
| `PUBLIC_URL` | 员工浏览器访问 Orvia 的地址。OAuth 回调和卡片链接用这个地址。 |
| `LLM_API_KEY`、`LLM_PROVIDER`、`LLM_MODEL` | 默认模型。 |

> **注意：** `SECRET_KEY` 设置后不能修改。修改后，库中所有加密的凭据都无法解密。

> **注意：** 不设置 `SECRET_KEY` 时，程序使用一个不安全的开发密钥，并在启动日志中警告。正式部署必须设置。

## 数据库连接的限制

- Orvia 用 Postgres 的会话级咨询锁保证同一会话的 run 依次执行，并用 LISTEN 接收通知。
- 这两项都需要会话级的连接。不要在 Orvia 和 Postgres 之间放事务模式的连接池（例如 PgBouncer 的 transaction 模式）。

## 角色

`ROLE` 决定进程做什么：

| 取值 | 进程做什么 |
| --- | --- |
| `all`（默认） | 同时当接入层和 worker。适合单机部署。 |
| `gateway` | 接入层：HTTP 接口、网页、飞书长连接。启动时执行数据库迁移。 |
| `worker` | 执行 run 和后台任务。 |

- 拆开部署时，所有进程使用同一个 Postgres。
- 只有接入层执行迁移。worker 先于接入层启动时，等待迁移完成后再开始工作。

## 首次部署

1. 创建 Postgres 数据库和用户。
2. 把二进制文件和 `.env` 放到服务器上。
3. 用进程管理工具（例如 systemd）启动 `orvia`。设置自动重启。
4. 确认服务在运行：

   ```bash
   curl <PUBLIC_URL>/healthz
   ```

5. 获取安装口令。还没有管理员时，启动日志中会打印 `setupCode`。也可以运行：

   ```bash
   orvia setup-code
   ```

6. 在浏览器中打开 `PUBLIC_URL`，填写安装口令，创建初始管理员。
7. 在管理后台配置飞书、沙箱、连接器和技能。

## 升级

1. 构建新的二进制文件。
2. 确认没有进行中的 run：

   ```sql
   select count(*) from runs where status in ('queued', 'running');
   ```

   结果不是 0 时，等待这些 run 结束。

   > **注意：** 进程收到停止信号后，最多等进行中的 run 90 秒。超过 90 秒的 run 会被中止。

3. 保留当前的二进制文件，作为回滚用的备份（例如改名为 `orvia.prev`）。
4. 用新的二进制文件替换当前文件。
5. 重启服务。启动时自动执行新的数据库迁移。
6. 确认 `/healthz` 正常，并在网页上发一条测试消息。

## 回滚

1. 用备份的二进制文件替换当前文件。
2. 重启服务。

> **注意：** 迁移不会自动回退。如果新版本加了迁移，回滚前先确认旧版本能使用新的表结构。
