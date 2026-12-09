import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { defineConfig, devices } from '@playwright/test'
import { TIMEZONE_ID } from './support/clock'
import { MOCK_IDP_PORT } from './support/sso'

const webPort = 4173
const backendPort = 8080
const mockIdpPort = MOCK_IDP_PORT
const isCI = !!process.env.CI
const backendBinary = join(
  tmpdir(),
  process.platform === 'win32'
    ? 'ai-trial-e2e-server.exe'
    : 'ai-trial-e2e-server',
)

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
      // go が mise の shim 経由で動くと（CI では make migrate-up の mise exec が go もインストールする）、
      // shim が .env.example の値で環境変数を上書きし、下の env がサーバーに届かない。
      // shim を通るのはビルドだけにして、サーバーはビルドしたバイナリを直接起動する
      command: `go build -o "${backendBinary}" ./cmd/server && "${backendBinary}"`,
      cwd: '../backend',
      url: `http://localhost:${backendPort}/health`,
      env: {
        PORT: String(backendPort),
        WEB_APP_ORIGIN: `http://localhost:${webPort}`,
        // .env.example の値はローカル開発用（vite dev の5173）のため、E2E の vite preview に合わせる
        SSO_MOCK_REDIRECT_URI: `http://localhost:${webPort}/sso/callback`,
      },
      // go build はコールドキャッシュ時に依存のコンパイルを含むため、既定の60秒では足りない場合がある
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
