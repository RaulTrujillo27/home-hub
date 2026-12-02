import { repeatProblem, repeatSummary } from './repeat'

const r = (extra: Partial<Parameters<typeof repeatSummary>[0]>) =>
  ({ repeat: 'every_days', interval_days: 1, weekdays: [], month_day: 0, ...extra }) as Parameters<typeof repeatSummary>[0]

describe('resumen de la repetición en lenguaje natural', () => {
  it('cada N días', () => {
    expect(repeatSummary(r({ interval_days: 1 }))).toBe('Cada día')
    expect(repeatSummary(r({ interval_days: 3 }))).toBe('Cada 3 días')
  })

  it('días de la semana, en orden de lunes a domingo', () => {
    expect(repeatSummary(r({ repeat: 'weekdays', weekdays: ['tue'] }))).toBe('Cada martes')
    expect(repeatSummary(r({ repeat: 'weekdays', weekdays: ['fri', 'tue'] }))).toBe('Cada martes y viernes')
    expect(repeatSummary(r({ repeat: 'weekdays', weekdays: ['mon', 'wed', 'fri'] }))).toBe('Cada lunes, miércoles y viernes')
    expect(repeatSummary(r({ repeat: 'weekdays', weekdays: ['sat', 'sun'] }))).toBe('Cada sábado y domingo')
    expect(repeatSummary(r({ repeat: 'weekdays', weekdays: ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun'] }))).toBe('Todos los días de la semana')
  })

  it('mensual: los días 29 a 31 avisan del último día del mes', () => {
    expect(repeatSummary(r({ repeat: 'monthly', month_day: 15 }))).toBe('El día 15 de cada mes')
    expect(repeatSummary(r({ repeat: 'monthly', month_day: 31 }))).toBe('El día 31 de cada mes (o el último)')
  })

  it('valida los parámetros como el servidor', () => {
    expect(repeatProblem(r({ interval_days: 0 }))).toBe('La repetición debe ser entre 1 y 365 días.')
    expect(repeatProblem(r({ interval_days: 366 }))).toBe('La repetición debe ser entre 1 y 365 días.')
    expect(repeatProblem(r({ repeat: 'weekdays', weekdays: [] }))).toBe('Elige al menos un día de la semana.')
    expect(repeatProblem(r({ repeat: 'monthly', month_day: 32 }))).toBe('Elige el día del mes (del 1 al 31).')
    expect(repeatProblem(r({ interval_days: 7 }))).toBeNull()
    expect(repeatSummary(r({ repeat: 'weekdays', weekdays: [] }))).toBe('')
  })
})

describe('una vez, sin fecha (#150)', () => {
  it('no tiene parámetros que validar y se resume como «Una vez, sin fecha»', () => {
    const once = r({ repeat: 'once', interval_days: 0 })
    expect(repeatProblem(once)).toBeNull()
    expect(repeatSummary(once)).toBe('Una vez, sin fecha')
  })
})
