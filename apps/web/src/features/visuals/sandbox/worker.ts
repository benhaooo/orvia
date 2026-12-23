// 沙箱里 Worker 的入口。第一条消息带来和页面直连的端口，之后只在这个端口上一问一答。

import type { UiOp } from "../types";
import { createRuntime } from "./runtime";

self.addEventListener(
  "message",
  (e) => {
    const run = createRuntime();
    const [port] = e.ports;
    port.addEventListener("message", ({ data }: MessageEvent<UiOp>) => port.postMessage(run(data)));
    port.start();
  },
  { once: true },
);
