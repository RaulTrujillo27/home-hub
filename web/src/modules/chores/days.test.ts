import { addDays, currentMonth, dayLabel, localDay, monthLabel, monthRange, onceSummary, overdueLabel, relativeDay, shiftMonth, todayIn } from './days'

describe('días en la zona horaria de la casa', () => {
  it('hoy y el mes actual se calculan en la zona de la casa, no la del navegador', () => {
    const now = new Date('2026-11-30T12:00:00Z')
    expect(todayIn('Europe/Madrid', now)).toBe('2026-11-30')
    expect(todayIn('Pacific/Auckland', now)).toBe('2026-12-01')
    expect(currentMonth('Pacific/Auckland', now)).toBe('2026-12')
    expect(todayIn('Zona/Inventada', now)).toBe('2026-11-30')
  })

  it('localDay lee el día local de una fecha UTC del servidor', () => {
    expect(localDay('2026-11-30 11:00:00.000Z', 'Europe/Madrid')).toBe('2026-11-30')
    expect(localDay('2026-11-30 11:00:00.000Z', 'Pacific/Auckland')).toBe('2026-12-01')
    expect(localDay('', 'UTC')).toBe('')
  })

  it('monthRange da los límites UTC del mes local, también con cambio de hora', () => {
    expect(monthRange('2026-10', 'Europe/Madrid')).toEqual({ start: '2026-09-30 22:00:00.000Z', end: '2026-10-31 23:00:00.000Z' })
    expect(monthRange('2026-12', 'Pacific/Auckland')).toEqual({ start: '2026-11-30 11:00:00.000Z', end: '2026-12-31 11:00:00.000Z' })
  })

  it('suma días y meses sin depender de la zona del navegador', () => {
    expect(addDays('2026-11-30', 1)).toBe('2026-12-01')
    expect(addDays('2026-03-28', 2)).toBe('2026-03-30')
    expect(addDays('2026-12-01', -1)).toBe('2026-11-30')
    expect(shiftMonth('2026-12', 1)).toBe('2027-01')
    expect(shiftMonth('2026-01', -1)).toBe('2025-12')
  })

  it('etiquetas en español', () => {
    expect(monthLabel('2026-12')).toBe('diciembre de 2026')
    expect(dayLabel('2026-12-02')).toBe('miércoles, 2 de diciembre')
    expect(relativeDay('2026-11-30', '2026-11-30')).toBe('Hoy')
    expect(relativeDay('2026-12-01', '2026-11-30')).toBe('Mañana')
    expect(relativeDay('2026-11-29', '2026-11-30')).toBe('Ayer')
    expect(relativeDay('2026-12-02', '2026-11-30')).toBe('miércoles, 2 de diciembre')
  })

  it('atrasadas: desde ayer, desde el día de la semana o desde la fecha', () => {
    expect(overdueLabel('2026-11-29', '2026-11-30')).toBe('Atrasada · desde ayer')
    expect(overdueLabel('2026-11-26', '2026-11-30')).toBe('Atrasada · desde el jueves')
    expect(overdueLabel('2026-11-12', '2026-11-30')).toBe('Atrasada · desde el 12 de noviembre')
  })
})

describe('onceSummary (#173)', () => {
  it('sin fecha, hoy, mañana, otro día y atrasada', () => {
    expect(onceSummary('', '2026-11-30')).toBe('Una vez, sin fecha')
    expect(onceSummary('2026-11-30', '2026-11-30')).toBe('Una vez, hoy')
    expect(onceSummary('2026-12-01', '2026-11-30')).toBe('Una vez, mañana')
    expect(onceSummary('2026-12-02', '2026-11-30')).toBe('Una vez, el miércoles, 2 de diciembre')
    expect(onceSummary('2026-11-29', '2026-11-30')).toBe('Una vez · Atrasada · desde ayer')
  })
})
