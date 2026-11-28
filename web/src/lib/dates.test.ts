import { formatDateTime, toIsoUtc } from './dates'

describe('fechas', () => {
  it('convierte la fecha UTC de PocketBase a ISO', () => {
    expect(toIsoUtc('2026-11-28 23:30:00.000Z')).toBe('2026-11-28T23:30:00.000Z')
    expect(toIsoUtc('no es fecha')).toBe('')
  })

  it('formatea en la zona horaria de la casa', () => {
    expect(formatDateTime('2026-11-28 23:30:00.000Z', 'America/New_York')).toMatch(/28.*18:30/)
    expect(formatDateTime('2026-11-28 23:30:00.000Z', 'Europe/Madrid')).toMatch(/29.*0:30/)
  })

  it('con una zona inválida usa UTC y con una fecha inválida devuelve vacío', () => {
    expect(formatDateTime('2026-11-28 23:30:00.000Z', 'Marte/Olympus')).toMatch(/28.*23:30/)
    expect(formatDateTime('', 'Europe/Madrid')).toBe('')
  })
})
