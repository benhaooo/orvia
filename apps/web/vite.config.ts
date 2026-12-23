import { cpSync, createReadStream, existsSync, statSync } from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { build, defineConfig, type Plugin } from "vite";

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

/**
 * `import code from "./x.ts?script"`：把模块连同依赖打包成一段独立脚本，以字符串导入。
 * 用于放进沙箱 iframe 的 Worker：那里没有网络，也不与主站同源，加载不了普通的脚本文件。
 */
function bundledScript(): Plugin {
  const suffix = "?script";
  return {
    name: "bundled-script",
    enforce: "pre",
    async resolveId(id, importer) {
      if (!id.endsWith(suffix)) return null;
      const file = await this.resolve(id.slice(0, -suffix.length), importer, { skipSelf: true });
      return file && file.id + suffix;
    },
    async load(id) {
      if (!id.endsWith(suffix)) return null;
      const result = await build({
        configFile: false,
        logLevel: "warn",
        build: {
          write: false,
          rolldownOptions: { input: id.slice(0, -suffix.length), output: { format: "iife" } },
        },
      });
      const [entry] = [result].flat().flatMap((r) => ("output" in r ? r.output : []));
      if (entry?.type !== "chunk") throw new Error(`no script built for ${id}`);
      for (const file of entry.moduleIds) this.addWatchFile(file);
      return `export default ${JSON.stringify(entry.code)}`;
    },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss(), pdfjsAssets(), bundledScript()],
  build: {
    rolldownOptions: {
      output: {
        codeSplitting: {
          includeDependenciesRecursively: true,
          groups: [
            { name: "react", test: /node_modules[\\/]react-dom[\\/]/ },
            { name: "primitives", test: /node_modules[\\/]@radix-ui[\\/]/ },
            {
              name: "markdown",
              test: /node_modules[\\/](react-markdown|remark-gfm|@streamdown[\\/]cjk|remend)[\\/]/,
            },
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
