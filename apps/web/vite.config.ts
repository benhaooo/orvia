import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { cpSync, createReadStream, existsSync, statSync } from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig, type Plugin } from "vite";

/**
 * pdf.js loads a few files at run time: character maps for Chinese, Japanese and Korean text whose fonts are not in
 * the PDF, the standard PDF fonts, and decoders for scanned images. They are served from /pdfjs/ as they are in the
 * package, and copied into the build.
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
        if (!file.startsWith(root + path.sep) || !existsSync(file) || !statSync(file).isFile()) return next();
        if (file.endsWith(".wasm")) res.setHeader("Content-Type", "application/wasm");
        createReadStream(file).pipe(res);
      });
    },
    writeBundle() {
      for (const d of dirs) cpSync(path.join(root, d), path.join(outDir, "pdfjs", d), { recursive: true });
    },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss(), pdfjsAssets()],
  // `@/…` is `src/…`, so imports don't depend on how deep a file sits.
  resolve: { alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) } },
  // Keep the Host header as-is so the API's same-origin check sees Origin == Host.
  server: { port: 5173, proxy: { "/api": { target: process.env.API_TARGET ?? "http://localhost:8790" } } },
});
