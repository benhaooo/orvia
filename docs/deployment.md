# 部署

一台 Linux 服务器、一个脚本、四个命令：

| 命令 | 作用 |
| --- | --- |
| `./orvia.sh install <网址>` | 首次安装 |
| `./orvia.sh upgrade <版本>` | 升级，先自动备份 |
| `./orvia.sh backup` | 立即备份 |
| `./orvia.sh restore <备份文件>` | 恢复备份，并换回备份时的版本 |

脚本用 Docker Compose 运行 4 个容器：

| 容器 | 作用 |
| --- | --- |
| `caddy` | 提供 HTTPS，把请求转给 Orvia |
| `orvia` | Orvia 本身，网页也在里面 |
| `postgres` | 存全部数据 |
| `backup` | 每天 3:00 备份数据库到 `backups/`，保留 14 天 |

模型、飞书、沙箱、连接器和技能都在安装后的管理后台里配置。

## 安装

准备：x86-64 Linux 服务器，装好 Docker 25 或以上（含 Docker Compose）；一个指向这台服务器的域名；80 和 443 端口空闲。

1. 从 [Releases](https://github.com/benhaooo/orvia/releases) 下载 `orvia-<版本>.tar.gz` 并解压。服务器不能访问外网时，再下载 `orvia-images-<版本>.tar.gz`，用 `docker load -i` 导入。
2. 运行：

   ```bash
   ./orvia.sh install https://ai.example.com
   ```

3. 打开网址，用脚本打印的安装口令创建管理员。
4. 把 `.env` 里的 `SECRET_KEY` 另存到别处，不要和备份放在一起。

> **注意：** `SECRET_KEY` 用来加密数据库里的凭据，不能修改，也不能丢。恢复备份时必须用同一个 `SECRET_KEY`；不一致时 Orvia 拒绝启动。

## 按需调整

以下情况修改 `.env`，然后运行 `./orvia.sh install`（网址没变时不用写），让改动生效：

- **域名不能从公网访问**：默认的自动申请证书不可用。把企业的证书放进 `certs/`，设置 `CADDY_TLS=tls /certs/cert.pem /certs/key.pem`。只是试用时，设置 `CADDY_TLS=tls internal`。
- **企业已有数据库**：从 `COMPOSE_PROFILES` 去掉 `postgres`，填写 `DATABASE_URL`。要求 Postgres 16 或以上，并且直连或使用会话模式的连接池，因为 Orvia 依赖会话级咨询锁和 `LISTEN`。备份和恢复由数据库一侧负责。
- **沙箱服务装在同一台机器**：CubeSandbox 会占用 80 和 443 端口。安装时网址带上别的端口（例如 `https://ai.example.com:8443`），并按脚本提示把 `HTTP_PORT` 改成空闲端口。后台「沙箱」里的地址用 `host.docker.internal` 代替 `127.0.0.1`，因为容器里的 `127.0.0.1` 是容器自己。沙箱模板构建见 [沙箱模板构建](sandbox-template.md)。

其他环境变量见仓库根目录的 `.env.example`，写进同一个 `.env` 即可。

## 企业有自己的网关

企业已经用 Nginx、负载均衡或 WAF 统一处理 HTTPS 时，不启动自带的 Caddy：

```bash
./orvia.sh install https://ai.example.com --no-caddy
```

网址仍然填员工访问的 `https://` 地址。然后让网关转发到 Orvia，以 Nginx 为例：

```nginx
server {
    listen 443 ssl;
    http2 on;
    server_name ai.example.com;
    # ssl_certificate 等按企业的配置填写

    client_max_body_size 110m;
    location / {
        proxy_pass http://127.0.0.1:8790;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_read_timeout 300s;
    }
}
```

其他网关按同样的要求配置：

| 要求 | 不满足时 |
| --- | --- |
| 对浏览器开启 HTTP/2 | 同时打开 6 个以上对话页时，新页面打不开 |
| 不缓冲、不压缩 `text/event-stream` 响应 | 回复不能逐字显示，要等很久才一次出现 |
| `X-Forwarded-For` 的最后一项是访问者的 IP | 所有人被当成同一个 IP，几个人输错密码会让全公司暂时无法用密码登录 |
| 请求体上限不小于 110 MB | 上传大附件或技能包失败（附件上限 50 MB，技能包上限 100 MB） |
| 读超时不短于 5 分钟 | 后台测试较慢的连接器时报错 |

网关在另一台机器时，在 `.env` 里设置 `ORVIA_BIND=0.0.0.0`，网关转发到这台服务器的 8790 端口，并用防火墙只允许网关访问这个端口。网关用公网 IP 连过来时，还要把它的 IP 填进 `TRUSTED_PROXIES`。

## 升级

```bash
./orvia.sh upgrade v1.2.0
```

脚本依次执行：下载新镜像、停止旧版本、备份、启动新版本。员工会遇到：

- 正在写的回复最多再等 1 分钟，写完才停。没写完的，员工会看到「处理到一半服务重启了，请再发一次」。
- 停止期间发来的消息会一直等待，重启后照常回复。
- 打开着的网页自动重连，不用刷新。

发布说明写明部署文件有变化时，先用新发布包里的文件覆盖旧文件（`.env`、`backups/` 和 `certs/` 不受影响），再升级。

## 退回旧版本

升级结束时，脚本会打印退回用的命令，例如：

```bash
./orvia.sh restore backups/orvia-v1.1.0-20261225-030000.dump
```

> **注意：** 这会丢失该备份之后的对话和设置，脚本会先请你确认。不能只换回旧镜像：新版本可能改过表结构，旧版本遇到新的表结构会拒绝启动。

## 备份

- `backups/` 和数据库在同一块磁盘上，要定期复制到另一台机器。
- 每季度在另一台机器上演练一次：安装同一个版本，把 `.env` 里的 `SECRET_KEY` 换成正式环境的，再用 `restore` 恢复，确认能登录、能看到历史对话。
- 备份不包含沙箱里的临时文件。附件和成品存在数据库里，包含在备份中。

## 排查问题

```bash
docker compose ps              # 各容器是否正常
docker compose logs orvia      # Orvia 日志
curl http://127.0.0.1:8790/healthz   # Orvia 和数据库是否连通
```

## 不用 Docker

企业不允许用 Docker 时，用 `make build-linux` 构建单个二进制文件，配好 `.env` 后由 systemd 托管，并自行准备 Postgres 和 HTTPS 代理。注意两点：

- `TimeoutStopSec` 设为 `120`，否则执行中的 run 可能被提前中断。
- `TRUSTED_PROXIES` 填代理的地址，例如 `127.0.0.1`。不填时，所有人会被当成同一个 IP，一起受登录失败次数的限制。

需要分开扩容时，用 `ROLE=gateway` 和 `ROLE=worker` 分别启动接入层和 worker，两者连同一个数据库。只有接入层执行迁移，worker 会等待迁移完成。

## 发布新版本

面向 Orvia 的维护者。在 `main` 上打标签并推送，CI（`.github/workflows/release.yml`）会构建镜像并创建 Release：

```bash
git tag v1.2.0 && git push origin v1.2.0
```

部署文件（`deploy/`）有变化时，在发布说明里写明。

版本号带 `-` 的是预览版，例如 `v0.1.0-preview.1`。预览版仅供试用，不保证能升级到后续版本。
