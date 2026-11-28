import { apiError } from '../../test/utils'
import { expectedMessage } from './errors'

describe('expectedMessage', () => {
  it('traduce el error de código de PocketBase', () => {
    expect(expectedMessage(apiError(400, 'Invalid or expired OTP'))).toBe(
      'El código no es válido o ha caducado. Revisa el correo o pide uno nuevo.',
    )
  })

  it('traduce un email mal formado', () => {
    expect(expectedMessage(apiError(400, 'Something went wrong.', { email: { code: 'validation_is_email' } }))).toBe(
      'El email no es válido.',
    )
  })

  it('usa el mensaje en español del 429 o uno por defecto', () => {
    expect(expectedMessage(apiError(429, 'Demasiadas peticiones. Espera.'), { hub: true })).toBe('Demasiadas peticiones. Espera.')
    expect(expectedMessage(apiError(429, 'Too Many Requests.'))).toBe(
      'Demasiados intentos. Espera un momento y vuelve a intentarlo.',
    )
  })

  it('sin conexión da un mensaje en español', () => {
    expect(expectedMessage(apiError(0, 'Failed to fetch'))).toMatch(/conectar/)
  })

  it('en rutas /api/hub usa el mensaje del servidor (ya en español)', () => {
    expect(expectedMessage(apiError(400, 'Código no válido'), { hub: true })).toBe('Código no válido')
  })

  it('otros 4xx de PocketBase en inglés → mensaje genérico en español', () => {
    expect(expectedMessage(apiError(400, 'Something went wrong while processing your request.'))).toBe(
      'No se ha podido completar la petición. Revisa los datos e inténtalo de nuevo.',
    )
  })

  it('errores inesperados (5xx o no HTTP) devuelven null', () => {
    expect(expectedMessage(apiError(500, 'boom'))).toBeNull()
    expect(expectedMessage(new Error('x'))).toBeNull()
  })
})
