# 沙箱模板构建

本文说明怎么构建一个新的沙箱模板，并在后台把它添加为规格。步骤以 CubeSandbox 为例。

在这些情况下构建新模板：

- 改了 `apps/sandbox/Dockerfile`（换预装软件、字体、技能依赖）。
- 需要新的 CPU 或内存配置。

后台「沙箱 → 规格 → 怎么构建模板」中有同样的步骤（`apps/web/src/features/admin/sandbox/Specs.tsx`）。改本文时，同步改那里。

## 准备

- 在沙箱服务所在的服务器上操作。
- 服务器要能访问外网。构建时要从 GitHub 下载 MiniMax 技能和 .NET。
- 准备至少 10 GB 空闲磁盘。镜像约 4.4 GB，模板约 4 GB。

> **注意：** 系统盘用量超过 80% 时，CubeSandbox 拒绝新建沙箱，所有智能体的电脑都会不可用。磁盘不够时，先删旧模板，再构建。

## 步骤

1. 只换 CPU 或内存时，跳过这一步。否则修改 `apps/sandbox/Dockerfile`。
   - `MINIMAX_SKILLS_REF` 必须和后台安装的 minimax-docx 版本一致。
2. 启动一个只监听本机的临时镜像仓库：

   ```bash
   docker run -d --name tmp-registry -p 127.0.0.1:5000:5000 registry:2
   ```

3. 构建镜像并推送到临时仓库。`<N>` 是新模板的版本号。

   ```bash
   docker build -t 127.0.0.1:5000/orvia-sandbox:<N> apps/sandbox
   ```

   ```bash
   docker push 127.0.0.1:5000/orvia-sandbox:<N>
   ```

4. 用镜像创建模板。`--cpu` 的单位是千分之一核，`--memory` 的单位是 MB。

   ```bash
   cubemastercli tpl create-from-image --image 127.0.0.1:5000/orvia-sandbox:<N> --alias orvia-sandbox-<N> --cpu <千分之一核> --memory <MB> --writable-layer-size 2Gi --enable-inject-envd --envd-path <envd 路径>
   ```

5. 确认模板状态是 `READY`：

   ```bash
   cubemastercli tpl status --job-id <上一步输出的 job id>
   ```

   - 上一步的进度连接可能断开并报 `invalid connection`。这时任务仍在运行。用这条命令查看状态，不要重新创建。
   - 别名没有生效时，用 `cubemastercli tpl set-alias` 补上。

   > **注意：** 模板状态变成 `READY` 前，不要删除镜像和临时仓库。

6. 打开后台「沙箱 → 规格」。新模板出现在「沙箱服务上的模板」中后，把它添加为规格，或把现有规格改为指向新模板。
7. 在一个开启了电脑的智能体上试用新规格。
8. 确认新模板可用后，清理：
   1. 删除不再使用的旧模板：`cubemastercli tpl delete <旧模板>`。
   2. 删除临时仓库：`docker rm -f tmp-registry`。
   3. 删除本地镜像：`docker rmi 127.0.0.1:5000/orvia-sandbox:<N>`。
