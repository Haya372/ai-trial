type Env = Record<string, string | undefined>

export function portFromEnv(
  name: string,
  fallback: number,
  env: Env = process.env,
): number {
  const value = env[name]
  if (value === undefined || value === '') {
    return fallback
  }

  const port = Number(value)
  if (!/^\d+$/.test(value) || port < 1 || port > 65535) {
    throw new Error(
      `${name} must be a port number between 1 and 65535, got "${value}"`,
    )
  }

  return port
}
