import { defineConfig } from 'vitest/config'

declare const process: { env: { VITE_BASE_PATH?: string } }

export default defineConfig({
  base: process.env.VITE_BASE_PATH || './',
  server: { proxy: { '/api': 'http://127.0.0.1:8080' } },
  test: { environment: 'jsdom' },
})
