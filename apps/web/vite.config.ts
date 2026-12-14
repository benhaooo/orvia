import { cpSync, createReadStream, existsSync, statSync } from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

/**
 * pdf.js 运行时需按需加载部分静态资源：用于未内嵌字体的中日韩字符集映射（cmaps）、PDF 标准字体以及扫描图像解码器。
 * 开发环境通过 /pdfjs/ 路由直接透传包内文件，构建时原样拷贝至输出目录。
 */
function pdfjsAssets(): Plugin {
  const root = path.dirname(createRequire(import.meta.url).resolve("pdfjs-dist/package.json"));
  const dirs = ["cmaps", "standard_fonts", "wasm", "iccs"];
  let outDir = "dist";
  return {
    name: "pdfjs-assets",
    configResolved(c) {
      outDir = path.resolve(c.root, c.build.outDir);
    },
    configureServer(server) {
      server.middlewares.use("/pdfjs", (req, res, next) => {
        const file = path.join(root, decodeURIComponent((req.url ?? "").split("?")[0]));
        if (!file.startsWith(root + path.sep) || !existsSync(file) || !statSync(file).isFile())
          return next();
        if (file.endsWith(".wasm")) res.setHeader("Content-Type", "application/wasm");
        createReadStream(file).pipe(res);
      });
    },
    writeBundle() {
      for (const d of dirs)
        cpSync(path.join(root, d), path.join(outDir, "pdfjs", d), { recursive: true });
    },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss(), pdfjsAssets()],
  build: {
    rolldownOptions: {
      output: {
        codeSplitting: {
          includeDependenciesRecursively: true,
          groups: [
            { name: "react", test: /node_modules[\\/]react-dom[\\/]/ },
            { name: "primitives", test: /node_modules[\\/]@radix-ui[\\/]/ },
            { name: "markdown", test: /node_modules[\\/](react-markdown|remark-gfm)[\\/]/ },
          ],
        },
      },
    },
  },
  resolve: { alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) } },
  // 保留原始 Host 请求头，确保后端同源校验时 Origin 与 Host 一致。
  server: {
    port: 5173,
    proxy: { "/api": { target: process.env.API_TARGET ?? "http://localhost:8790" } },
  },
});
