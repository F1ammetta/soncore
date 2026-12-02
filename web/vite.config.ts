import { svelte } from '@sveltejs/vite-plugin-svelte'
import tailwindcss from '@tailwindcss/vite'
import { defineConfig } from 'vite'

// Build output goes to web/dist, which `make web` copies into
// internal/webui/dist for embedding.
//
// `npm run dev` proxies the API to a running Soncore instance (default
// 127.0.0.1:4533, override with SONCORE_DEV_SERVER). Without this the Vite
// server answers /rest and /api itself and every request 404s.
const target = process.env.SONCORE_DEV_SERVER || 'http://127.0.0.1:4533'

export default defineConfig({
  plugins: [svelte(), tailwindcss()],
  server: {
    proxy: {
      '/api': { target, changeOrigin: false },
      '/rest': { target, changeOrigin: false },
      '/healthz': { target, changeOrigin: false },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
})
