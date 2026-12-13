import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { resolve } from 'node:path'
import { defineConfig } from 'vitest/config'
import { portFromEnv } from './env-port.ts'

// 使用中のポートから別のポートへ切り替わると、別のworktreeのサーバーと気づかず組み合わさるため、
// 指定したポートで起動できなければエラーで止める（ADR-048）
const strictPort = true

export default defineConfig({
  plugins: [tailwindcss(), react()],
  resolve: {
    alias: {
      '@': resolve(import.meta.dirname, './src'),
    },
  },
  server: {
    port: portFromEnv('WEB_PORT', 5173),
    strictPort,
    proxy: {
      '/api': {
        target: `http://localhost:${portFromEnv('BACKEND_PORT', 8080)}`,
        rewrite: (path) => path.replace(/^\/api/, ''),
      },
    },
  },
  preview: {
    strictPort,
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['./src/test-setup.ts'],
    // モックの呼び出し履歴が前のテストから残り、呼ばれていないのにアサーションが通るのを防ぐ
    clearMocks: true,
  },
})
