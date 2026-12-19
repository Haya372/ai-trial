import { portFromEnv } from '../../web/env-port'

// 開発サーバーと同じポートを使う。ポートはworktreeごとに割り当てられるため（ADR-049）、
// ローカルでは make dev/up で起動した自分のworktreeの環境に対してテストできる
export const WEB_PORT = portFromEnv('WEB_PORT', 5173)
export const BACKEND_PORT = portFromEnv('BACKEND_PORT', 8080)
export const MOCK_IDP_PORT = portFromEnv('MOCK_IDP_PORT', 9400)
