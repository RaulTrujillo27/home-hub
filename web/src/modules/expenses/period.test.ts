import { currentMonth, dayLabel, localDay, monthLabel, monthRange, noonUtc, shiftMonth, todayIn } from './period'

describe('fechas en la zona horaria de la casa', () => {
  it('noonUtc guarda las 12:00 locales del día elegido (con y sin horario de verano)', () => {
    expect(noonUtc('2026-10-31', 'Europe/Madrid')).toBe('2026-10-31 11:00:00.000Z')
    expect(noonUtc('2026-07-15', 'Europe/Madrid')).toBe('2026-07-15 10:00:00.000Z')
    expect(noonUtc('2026-11-01', 'Pacific/Auckland')).toBe('2026-10-31 23:00:00.000Z')
    expect(noonUtc('2026-11-01', 'America/Los_Angeles')).toBe('2026-11-01 20:00:00.000Z')
  })

  it('monthRange da los límites UTC del mes local, también con cambio de hora', () => {
    expect(monthRange('2026-10', 'Europe/Madrid')).toEqual({ start: '2026-09-30 22:00:00.000Z', end: '2026-10-31 23:00:00.000Z' })
    expect(monthRange('2026-03', 'Europe/Madrid')).toEqual({ start: '2026-02-28 23:00:00.000Z', end: '2026-03-31 22:00:00.000Z' })
    expect(monthRange('2026-12', 'UTC')).toEqual({ start: '2026-12-01 00:00:00.000Z', end: '2027-01-01 00:00:00.000Z' })
  })

  it('un gasto del día elegido cae en su mes local aunque en UTC sea otro mes', () => {
    const saved = noonUtc('2026-11-01', 'Pacific/Auckland')
    const { start, end } = monthRange('2026-11', 'Pacific/Auckland')
    expect(saved >= start && saved < end).toBe(true)
    expect(localDay(saved, 'Pacific/Auckland')).toBe('2026-11-01')
    const lastDay = noonUtc('2026-10-31', 'Europe/Madrid')
    const oct = monthRange('2026-10', 'Europe/Madrid')
    expect(lastDay >= oct.start && lastDay < oct.end).toBe(true)
  })

  it('hoy y el mes actual se calculan en la zona de la casa', () => {
    const now = new Date('2026-11-30T23:30:00Z')
    expect(todayIn('Europe/Madrid', now)).toBe('2026-12-01')
    expect(currentMonth('Europe/Madrid', now)).toBe('2026-12')
    expect(currentMonth('UTC', now)).toBe('2026-11')
  })

  it('una zona desconocida cae a UTC sin romper', () => {
    expect(noonUtc('2026-11-01', 'Nope/Nowhere')).toBe('2026-11-01 12:00:00.000Z')
  })

  it('navega entre meses y los nombra en español', () => {
    expect(shiftMonth('2026-12', 1)).toBe('2027-01')
    expect(shiftMonth('2026-01', -1)).toBe('2025-12')
    expect(monthLabel('2026-11')).toBe('noviembre de 2026')
    expect(monthLabel('2026-11', { short: true })).toBe('nov')
    expect(dayLabel('2026-11-28')).toBe('sábado, 28 de noviembre')
  })
})
