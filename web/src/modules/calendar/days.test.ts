import {
  addDays, addMinutes, agendaDayLabel, dayLabel, localDay, localTime, monthGrid, monthLabel, monthOf, shiftMonth, todayIn, zonedToUtc,
} from './days'

describe('días y horas en la zona de la casa', () => {
  it('hoy se calcula en la zona de la casa, no en la del navegador', () => {
    const now = new Date('2026-12-01T12:00:00Z')
    expect(todayIn('Europe/Madrid', now)).toBe('2026-12-01')
    expect(todayIn('Pacific/Auckland', now)).toBe('2026-12-02')
    expect(todayIn('America/Los_Angeles', new Date('2026-12-01T05:00:00Z'))).toBe('2026-11-30')
    expect(todayIn('Zona/Inventada', now)).toBe('2026-12-01')
  })

  it('día y hora locales de una fecha UTC del servidor', () => {
    expect(localDay('2026-12-01 20:00:00.000Z', 'Europe/Madrid')).toBe('2026-12-01')
    expect(localDay('2026-12-01 20:00:00.000Z', 'Pacific/Auckland')).toBe('2026-12-02')
    expect(localTime('2026-12-01 20:00:00.000Z', 'Pacific/Auckland')).toBe('09:00')
    expect(localTime('2026-12-01 20:00:00.000Z', 'Europe/Madrid')).toBe('21:00')
    expect(localDay('', 'UTC')).toBe('')
  })

  it('convierte una hora local de la casa a UTC, también con cambio de hora', () => {
    expect(zonedToUtc('2026-12-03', '10:00', 'Europe/Madrid')).toBe('2026-12-03 09:00:00.000Z')
    expect(zonedToUtc('2026-07-03', '10:00', 'Europe/Madrid')).toBe('2026-07-03 08:00:00.000Z')
    expect(zonedToUtc('2026-12-03', '09:30', 'Pacific/Auckland')).toBe('2026-12-02 20:30:00.000Z')
    // 02:30 no existe el 29 de marzo en Madrid: se adelanta lo que dura el salto (03:30).
    expect(zonedToUtc('2026-03-29', '02:30', 'Europe/Madrid')).toBe('2026-03-29 01:30:00.000Z')
    // 02:30 se repite el 25 de octubre: la primera.
    expect(zonedToUtc('2026-10-25', '02:30', 'Europe/Madrid')).toBe('2026-10-25 00:30:00.000Z')
  })

  it('suma minutos y días sin depender del navegador', () => {
    expect(addMinutes('2026-12-03 22:30:00.000Z', 60)).toBe('2026-12-03 23:30:00.000Z')
    expect(addDays('2026-11-30', 1)).toBe('2026-12-01')
    expect(addDays('2026-03-28', 2)).toBe('2026-03-30')
    expect(shiftMonth('2026-12', 1)).toBe('2027-01')
    expect(monthOf('2026-12-31')).toBe('2026-12')
  })

  it('el mes son 6 semanas desde el lunes', () => {
    const grid = monthGrid('2026-12')
    expect(grid).toHaveLength(42)
    expect(grid[0]).toBe('2026-11-30')
    expect(grid[41]).toBe('2027-01-10')
    expect(monthGrid('2026-11')[0]).toBe('2026-10-26')
    expect(monthGrid('2027-02')[0]).toBe('2027-02-01')
  })

  it('etiquetas en español', () => {
    expect(monthLabel('2026-12')).toBe('diciembre de 2026')
    expect(dayLabel('2026-12-02')).toBe('miércoles, 2 de diciembre')
    expect(agendaDayLabel('2026-12-01', '2026-12-01')).toBe('Hoy')
    expect(agendaDayLabel('2026-12-02', '2026-12-01')).toBe('Mañana')
    expect(agendaDayLabel('2026-12-06', '2026-12-01')).toBe('dom 6 dic')
  })
})
