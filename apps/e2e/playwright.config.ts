import { defineConfig, devices } from '@playwright/test'
import { TIMEZONE_ID } from './support/clock'

const webPort = 4173
const backendPort = 8080
const isCI = !!process.env.CI

export default defineConfig({
  testDir: './tests',
  // テストデータはテストごとに UUID のユーザーで分離しているため、spec 内のテストも並列に実行する
  fullyParallel: true,
  forbidOnly: isCI,
  retries: isCI ? 1 : 0,
  // CI の既定（CPU コア数の半分）では並列度が低いため、全コアを使う。
  // バックエンド・vite preview・Postgres も同じマシンで動くため、増やす場合は実行時間と安定性を計測して決める
  workers: isCI ? '100%' : undefined,
  reporter: isCI ? [['github'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL: `http://localhost:${webPort}`,
    locale: 'ja-JP',
    timezoneId: TIMEZONE_ID,
    trace: 'retain-on-failure',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: [
    {
      command: 'go run ./cmd/server',
      cwd: '../backend',
      url: `http://localhost:${backendPort}/health`,
      env: { PORT: String(backendPort) },
      // go run はコールドキャッシュ時にコンパイルを含むため、既定の60秒では足りない場合がある
      timeout: 180_000,
      reuseExistingServer: !isCI,
    },
    {
      command: `pnpm --filter web exec vite preview --port ${webPort} --strictPort`,
      url: `http://localhost:${webPort}`,
      reuseExistingServer: !isCI,
    },
  ],
})
