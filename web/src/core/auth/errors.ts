import { ClientResponseError } from 'pocketbase'

const OFFLINE = 'Sin conexión. No se puede conectar con el servidor. Comprueba tu conexión e inténtalo de nuevo.'
const TOO_MANY = 'Demasiados intentos. Espera un momento y vuelve a intentarlo.'
const INVALID_CODE = 'El código no es válido o ha caducado. Revisa el correo o pide uno nuevo.'
const GENERIC = 'No se ha podido completar la petición. Revisa los datos e inténtalo de nuevo.'

/**
 * Spanish, user-facing text for an expected error, or null when the error is
 * unexpected (5xx, programming errors) and must reach the ErrorBoundary.
 * `hub: true` marks our own /api/hub routes, whose messages are already Spanish;
 * PocketBase's built-in endpoints answer in English and are translated here.
 */
export function expectedMessage(err: unknown, opts: { hub?: boolean } = {}): string | null {
  if (!(err instanceof ClientResponseError)) return null
  const message: string = typeof err.response?.message === 'string' ? err.response.message : ''
  if (err.status === 0) return OFFLINE
  if (err.status >= 500) return null
  if (opts.hub && message) return message
  if (err.status === 429) return TOO_MANY
  if (message === 'Invalid or expired OTP') return INVALID_CODE
  const data = err.response?.data ?? {}
  if (data.email) return 'El email no es válido.'
  if (data.otpId || data.password) return INVALID_CODE
  return GENERIC
}

/** Rethrow-or-message helper for mutations: unexpected errors go to the ErrorBoundary. */
export function isUnexpected(err: unknown, opts: { hub?: boolean } = {}): boolean {
  return expectedMessage(err, opts) === null
}
