import { addDays, dayLabel, daysBetween, localDay, todayIn, weekDays, weekLabel, weekRange, weekStart } from './days'

describe('semanas en la zona horaria de la casa', () => {
  it('hoy se calcula en la zona de la casa, no la del navegador', () => {
    const now = new Date('2026-11-30T12:00:00Z')
    expect(todayIn('Europe/Madrid', now)).toBe('2026-11-30')
    expect(todayIn('Pacific/Auckland', now)).toBe('2026-12-01')
    expect(todayIn('Zona/Inventada', now)).toBe('2026-11-30')
  })

  it('localDay lee el día local de una fecha UTC del servidor', () => {
    expect(localDay('2026-11-30 11:00:00.000Z', 'Europe/Madrid')).toBe('2026-11-30')
    expect(localDay('2026-11-30 23:00:00.000Z', 'Pacific/Auckland')).toBe('2026-12-01')
    expect(localDay('', 'UTC')).toBe('')
  })

  it('la semana empieza en lunes', () => {
    expect(weekStart('2026-11-30')).toBe('2026-11-30')
    expect(weekStart('2026-12-06')).toBe('2026-11-30')
    expect(weekStart('2026-12-02')).toBe('2026-11-30')
    expect(weekStart('2027-01-01')).toBe('2026-12-28')
    expect(weekDays('2026-11-30')).toEqual([
      '2026-11-30', '2026-12-01', '2026-12-02', '2026-12-03', '2026-12-04', '2026-12-05', '2026-12-06',
    ])
  })

  it('weekRange da los límites UTC de la semana local, también con cambio de hora', () => {
    expect(weekRange('2026-11-30', 'Europe/Madrid')).toEqual({ start: '2026-11-29 23:00:00.000Z', end: '2026-12-06 23:00:00.000Z' })
    // 25 Oct 2026: Madrid goes from UTC+2 to UTC+1.
    expect(weekRange('2026-10-19', 'Europe/Madrid')).toEqual({ start: '2026-10-18 22:00:00.000Z', end: '2026-10-25 23:00:00.000Z' })
  })

  it('aritmética y etiquetas de días', () => {
    expect(addDays('2026-11-30', 7)).toBe('2026-12-07')
    expect(addDays('2026-12-01', -1)).toBe('2026-11-30')
    expect(daysBetween('2026-11-30', '2026-12-13')).toBe(13)
    expect(dayLabel('2026-12-02')).toBe('miércoles, 2 de diciembre')
    expect(weekLabel('2026-11-30')).toBe('30 nov – 6 dic')
    expect(weekLabel('2026-12-28')).toBe('28 dic – 3 ene')
  })
})
