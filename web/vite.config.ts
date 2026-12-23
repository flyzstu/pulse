import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { VitePWA } from "vite-plugin-pwa";
import { fileURLToPath } from "node:url";

export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    // injectManifest: our own service worker handles precaching plus
    // Web Push display and notification click-through (src/workers/sw.ts).
    VitePWA({
      strategies: "injectManifest",
      srcDir: "src/workers",
      filename: "sw.ts",
      registerType: "autoUpdate",
      includeAssets: ["favicon.svg", "apple-touch-icon.png", "icons/badge-96.png"],
      manifest: {
        name: "Pulse — Personal Notification Hub",
        short_name: "Pulse",
        description: "Quiet. Clear. Intelligent. A unified hub for messages from every system, service and agent.",
        id: "/",
        start_url: "/",
        scope: "/",
        display: "standalone",
        orientation: "portrait-primary",
        background_color: "#f7f8fa",
        theme_color: "#3978ea",
        lang: "en",
        categories: ["productivity", "utilities"],
        icons: [
          { src: "/icons/icon-192.png", sizes: "192x192", type: "image/png" },
          { src: "/icons/icon-512.png", sizes: "512x512", type: "image/png" },
          { src: "/icons/icon-maskable-512.png", sizes: "512x512", type: "image/png", purpose: "maskable" },
        ],
      },
      devOptions: { enabled: false },
    }),
  ],
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
  server: {
    port: 5173,
    strictPort: false,
    // Dev proxy to a running Pulse backend (or `npm run dev:mock`).
    // Set PULSE_API_PROXY=http://localhost:8080 to enable. ws:true carries
    // the /api/v1/ws upgrade through the same origin.
    proxy: process.env.PULSE_API_PROXY
      ? {
          "/api": { target: process.env.PULSE_API_PROXY, changeOrigin: true, ws: true },
        }
      : undefined,
  },
  preview: { port: 4173 },
});
