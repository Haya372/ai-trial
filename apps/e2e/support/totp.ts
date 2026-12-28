import { createHmac } from 'node:crypto'
import { setTimeout as sleep } from 'node:timers/promises'

// SPEC-016「認証アプリ」: SHA-1・6桁・時間ステップ30秒
const STEP_MS = 30_000
const DIGITS = 6
const BASE32_ALPHABET = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'

function decodeBase32(text: string): Buffer {
  const normalized = text.replace(/\s/g, '').toUpperCase()
  let bits = 0
  let value = 0
  const bytes: number[] = []
  for (const char of normalized) {
    const index = BASE32_ALPHABET.indexOf(char)
    if (index === -1) {
      throw new Error(`secret is not Base32: unexpected "${char}"`)
    }
    value = (value << 5) | index
    bits += 5
    if (bits >= 8) {
      bits -= 8
      bytes.push((value >>> bits) & 0xff)
    }
  }
  return Buffer.from(bytes)
}

/** RFC 6238 の TOTP（HMAC-SHA1・6桁）を、指定した時間ステップで計算する */
export function generateTotp(secret: Buffer, timeStep: number): string {
  const counter = Buffer.alloc(8)
  counter.writeBigUInt64BE(BigInt(timeStep))
  const hmac = createHmac('sha1', secret).update(counter).digest()
  // RFC 4226 の動的切り捨て
  const offset = (hmac.at(-1) ?? 0) & 0x0f
  const binary = hmac.readUInt32BE(offset) & 0x7fffffff
  return String(binary % 10 ** DIGITS).padStart(DIGITS, '0')
}

const currentStep = () => Math.floor(Date.now() / STEP_MS)

/** 画面に表示された秘密鍵から、サーバーが受け付ける未使用のコードを順に返す認証アプリ */
export class Authenticator {
  private readonly secret: Buffer
  private lastStep = Number.NEGATIVE_INFINITY

  /** @param displayedSecret 「2要素認証を有効にする」ダイアログに表示されたキー（空白区切りのBase32） */
  constructor(displayedSecret: string) {
    this.secret = decodeBase32(displayedSecret)
  }

  /** 前回返したコードより後の時間ステップのコードを返す。受け付けられる範囲を超える場合は待つ */
  async nextCode(): Promise<string> {
    // サーバーは最後に受け付けた時間ステップ以前のコードを拒否し、現在の前後1ステップを受け付ける（SPEC-016）。
    // 実時間を待たずに2回使えるよう、2回目は次の時間ステップのコードにする
    const step = Math.max(this.lastStep + 1, currentStep())
    const waitMs = (step - 1) * STEP_MS - Date.now()
    if (waitMs > 0) {
      await sleep(waitMs)
    }
    this.lastStep = step
    return generateTotp(this.secret, step)
  }
}
