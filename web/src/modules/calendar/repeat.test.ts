import { repeatSummary, repeatWarning } from './repeat'

describe('resumen de la repetición', () => {
  it('en lenguaje natural según el primer día', () => {
    expect(repeatSummary('none', '2026-12-03', '')).toBe('No se repite')
    expect(repeatSummary('daily', '2026-12-03', '')).toBe('Todos los días')
    expect(repeatSummary('weekly', '2026-12-03', '')).toBe('Cada semana, los jueves')
    expect(repeatSummary('weekly', '2026-12-05', '')).toBe('Cada semana, los sábados')
    expect(repeatSummary('monthly', '2026-12-15', '')).toBe('Cada mes, el día 15')
    expect(repeatSummary('yearly', '2026-12-03', '')).toBe('Cada año, el 3 de diciembre')
    expect(repeatSummary('weekly', '2026-12-03', '2027-03-04')).toBe('Cada semana, los jueves, hasta el 4 de marzo de 2027')
  })

  it('avisa del último día en los días 29 a 31 y del 29 de febrero', () => {
    expect(repeatWarning('monthly', '2026-12-28')).toBe('')
    expect(repeatWarning('monthly', '2026-12-31')).toBe('Los meses que no tengan día 31 se repetirá el último día del mes.')
    expect(repeatWarning('monthly', '2027-01-29')).toBe('Los meses que no tengan día 29 se repetirá el último día del mes.')
    expect(repeatWarning('yearly', '2028-02-29')).toBe('Los años que no son bisiestos se repetirá el 28 de febrero.')
    expect(repeatWarning('weekly', '2026-12-31')).toBe('')
  })
})
