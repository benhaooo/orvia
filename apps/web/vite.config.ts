import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";

export default defineConfig({
  plugins: [react(), tailwindcss()],
  // `@/…` is `src/…`, so imports don't depend on how deep a file sits.
  resolve: { alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) } },
  // Keep the Host header as-is so the API's same-origin check sees Origin == Host.
  server: { port: 5173, proxy: { "/api": { target: process.env.API_TARGET ?? "http://localhost:8790" } } },
});
