// Kept as its own module so tests can replace it: jsdom does not allow
// stubbing window.location.assign.
export function redirectTo(url: string): void {
  window.location.assign(url)
}
