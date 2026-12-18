import { portFromEnv } from '../../web/env-port'

// 開発サーバーと別のポートにして、同じworktreeで開発サーバーを動かしたまま実行できるようにする（ADR-048）
export const WEB_PORT = portFromEnv('E2E_WEB_PORT', 4173)
export const BACKEND_PORT = portFromEnv('E2E_BACKEND_PORT', 8081)
export const MOCK_IDP_PORT = portFromEnv('E2E_MOCK_IDP_PORT', 9401)
