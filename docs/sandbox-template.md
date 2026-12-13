# 沙箱模板构建

修改 `apps/sandbox/Dockerfile` 或需要新的 CPU / 内存规格时，按以下步骤构建模板（以 CubeSandbox 为例）。改动本文时同步更新后台提示（`apps/web/src/features/admin/sandbox/Specs.tsx`）。

## 准备

- 在沙箱服务器上操作，且能访问外网（构建需从 GitHub 下载 MiniMax 技能与 .NET）。
- 预留至少 10 GB 空闲磁盘（镜像约 4.4 GB，模板约 4 GB）。

> **注意：** 系统盘使用率超过 80% 时 CubeSandbox 会拒绝新建沙箱，导致所有智能体「电脑」不可用；空间不足时先删旧模板。

## 步骤

1. 修改 `apps/sandbox/Dockerfile`（仅调 CPU/内存可跳过）；`MINIMAX_SKILLS_REF` 须与后台安装的 `minimax-docx` 版本一致。
2. 启动仅监听本机的临时镜像仓库：

   ```bash
   docker run -d --name tmp-registry -p 127.0.0.1:5000:5000 registry:2
   ```

3. 构建并推送镜像（`<N>` 为版本号）：

   ```bash
   docker build -t 127.0.0.1:5000/orvia-sandbox:<N> apps/sandbox
   docker push 127.0.0.1:5000/orvia-sandbox:<N>
   ```

4. 创建模板（`--cpu` 单位为千分之一核，`--memory` 单位为 MB）：

   ```bash
   cubemastercli tpl create-from-image --image 127.0.0.1:5000/orvia-sandbox:<N> --alias orvia-sandbox-<N> --cpu <千分之一核> --memory <MB> --writable-layer-size 2Gi --enable-inject-envd --envd-path <envd 路径>
   ```

5. 检查模板状态直至变为 `READY`：

   ```bash
   cubemastercli tpl status --job-id <上一步输出的 job id>
   ```

   - 若上一步断开并报 `invalid connection`，任务仍在后台运行，用此命令查看即可，勿重复创建。
   - 别名未生效时用 `cubemastercli tpl set-alias` 补设。

   > **注意：** 状态变为 `READY` 前勿删除镜像和临时仓库。

6. 在后台「沙箱 → 规格」将新模板添加为规格（或更新已有规格指向），在开启「电脑」的智能体上试用确认。
7. 清理旧资源：

   ```bash
   cubemastercli tpl delete <旧模板>
   docker rm -f tmp-registry
   docker rmi 127.0.0.1:5000/orvia-sandbox:<N>
   ```
