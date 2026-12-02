import { defineConfig, devices } from '@playwright/test'
import { TIMEZONE_ID } from './support/clock'

const webPort = 4173
const backendPort = 8080
const mockIdpPort = 9400
const isCI = !!process.env.CI

export default defineConfig({
  testDir: './tests',
  fullyParallel: true,
  forbidOnly: isCI,
  retries: isCI ? 1 : 0,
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
      env: {
        PORT: String(backendPort),
        WEB_APP_ORIGIN: `http://localhost:${webPort}`,
      },
      // go run はコールドキャッシュ時にコンパイルを含むため、既定の60秒では足りない場合がある
      timeout: 180_000,
      reuseExistingServer: !isCI,
    },
    {
      command: 'go run .',
      cwd: '../mock-idp',
      url: `http://localhost:${mockIdpPort}/.well-known/openid-configuration`,
      env: {
        PORT: String(mockIdpPort),
        // ブラウザとバックエンドが同じURLで到達できる発行者にする（SPEC-012）
        ISSUER: `http://localhost:${mockIdpPort}`,
        REDIRECT_URIS: `http://localhost:${webPort}/sso/callback`,
      },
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
