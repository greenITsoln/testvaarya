import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vite'

const webRoot = fileURLToPath(new URL('.', import.meta.url))
const apiTarget = process.env.VARYAA_API_PROXY_TARGET || 'http://127.0.0.1:18080'

export default defineConfig({
  root: webRoot,
  build: {
    outDir: 'dist',
    emptyOutDir: false,
  },
  preview: {
    host: '127.0.0.1',
    strictPort: true,
    port: Number(process.env.VARYAA_WEB_PORT || 5173),
    proxy: {
      '/api': { target: apiTarget, changeOrigin: true },
      '/livez': { target: apiTarget, changeOrigin: true },
      '/readyz': { target: apiTarget, changeOrigin: true },
    },
  },
})