import { readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { defineConfig, devices } from '@playwright/test'
import { TIMEZONE_ID } from './support/clock'
import {
  BACKEND_PORT as backendPort,
  MOCK_IDP_PORT as mockIdpPort,
  WEB_PORT as webPort,
} from './support/ports'

const isCI = !!process.env.CI
// ローカルでは、make dev/up で起動済みの環境があれば使い回す。ポートはworktreeごとに割り当てられ、
// 他のworktreeと重ならないため、別のworktreeのサーバーに接続することはない（ADR-049）。
// CIでは毎回、ビルドした成果物からサーバーを起動する
const reuseExistingServer = !isCI
// このworktreeの .dev-env/ports.env に保存した番号。なければ undefined
const worktreeSlot = (() => {
  try {
    const portsEnv = readFileSync(
      join(import.meta.dirname, '../../.dev-env/ports.env'),
      'utf8',
    )
    return /^DEV_ENV_SLOT=(\d+)$/m.exec(portsEnv)?.[1]
  } catch {
    return undefined
  }
})()
// miseを通さずに実行すると（VS CodeのPlaywright拡張など）ポートが既定値になり、メインのworktreeで
// 起動中のサーバーを使い回してしまう。別のworktreeのシェルから引き継いだ環境変数でも同じことが起きるため、
// 環境変数の番号がこのworktreeの番号と一致しなければ、ローカルでは止める
if (
  !isCI &&
  (!process.env.DEV_ENV_SLOT || process.env.DEV_ENV_SLOT !== worktreeSlot)
) {
  throw new Error(
    'E2Eテストは、このworktreeで `mise exec -- pnpm --filter e2e test` のように mise を通して実行してください。' +
      'mise を通すと、このworktreeに割り当てたポートを使います（ADR-049）',
  )
}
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
      // shim が mise.toml の [env]（.env.example を含む）の値で環境変数を上書きし、下の env がサーバーに届かない。
      // shim を通るのはビルドだけにして、サーバーはビルドしたバイナリを直接起動する
      command: `go build -o "${backendBinary}" ./cmd/server && "${backendBinary}"`,
      cwd: '../backend',
      url: `http://localhost:${backendPort}/health`,
      env: {
        PORT: String(backendPort),
        WEB_APP_ORIGIN: `http://localhost:${webPort}`,
        // mise を通さずに実行した場合も、下のポートと組み合わせが合うよう明示する
        SSO_MOCK_ISSUER: `http://localhost:${mockIdpPort}`,
        SSO_MOCK_REDIRECT_URI: `http://localhost:${webPort}/sso/callback`,
      },
      // go build はコールドキャッシュ時に依存のコンパイルを含むため、既定の60秒では足りない場合がある
      timeout: 180_000,
      reuseExistingServer,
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
      reuseExistingServer,
    },
    {
      command: `pnpm --filter web exec vite preview --port ${webPort}`,
      url: `http://localhost:${webPort}`,
      // vite preview は vite.config.ts の server.proxy を使うため、プロキシ先を上のバックエンドにする
      env: { BACKEND_PORT: String(backendPort) },
      reuseExistingServer,
    },
  ],
})
