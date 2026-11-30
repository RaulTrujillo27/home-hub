import { formatAmount, formatQuantity, ingredientLine, isCountUnit, scaleQuantity } from './scale'

const ing = (text: string, quantity: number | null, unit: string, name: string) => ({ text, quantity, unit, name })

describe('escalar por raciones (D3)', () => {
  it('multiplica por raciones nuevas ÷ raciones de la receta, sin ruido de coma flotante', () => {
    expect(scaleQuantity(200, 'g', 4, 6)).toBe(300)
    expect(scaleQuantity(0.1, 'g', 1, 3)).toBe(0.3)
    expect(scaleQuantity(0.333, 'taza', 1, 3)).toBe(1)
    expect(scaleQuantity(1.5, 'vaso', 4, 2)).toBe(0.75)
    expect(scaleQuantity(100, 'g', 3, 1)).toBe(33.33)
    expect(scaleQuantity(0.005, 'g', 1, 1)).toBe(0.01)
  })

  it('lo que va por unidades se redondea hacia arriba (regla documentada)', () => {
    expect(isCountUnit('')).toBe(true)
    expect(isCountUnit('diente')).toBe(true)
    expect(isCountUnit('g')).toBe(false)
    expect(scaleQuantity(0.5, '', 4, 2)).toBe(1)
    expect(scaleQuantity(3, 'diente', 4, 5)).toBe(4)
    expect(scaleQuantity(2, '', 4, 4)).toBe(2)
  })

  it('redondeo amable al mostrar: ½, ¼, ¾ y como mucho 2 decimales con coma', () => {
    expect(formatQuantity(0.5)).toBe('½')
    expect(formatQuantity(1.5)).toBe('1 ½')
    expect(formatQuantity(0.25)).toBe('¼')
    expect(formatQuantity(2.75)).toBe('2 ¾')
    expect(formatQuantity(33.33)).toBe('33,33')
    expect(formatQuantity(1.1)).toBe('1,1')
    expect(formatQuantity(300)).toBe('300')
    expect(formatQuantity(0.30000000000000004)).toBe('0,3')
  })

  it('formatAmount enseña lo que manda el servidor tal cual, con coma decimal', () => {
    expect(formatAmount(1.5)).toBe('1,5')
    expect(formatAmount(300)).toBe('300')
    expect(formatAmount(0.33)).toBe('0,33')
  })

  it('la línea escalada; sin cambio de raciones o sin cantidad, el texto original', () => {
    const harina = ing('200 g de harina', 200, 'g', 'harina')
    expect(ingredientLine(harina, 4, 4)).toBe('200 g de harina')
    expect(ingredientLine(harina, 4, 6)).toBe('300 g de harina')
    expect(ingredientLine(ing('2-3 dientes de ajo', 3, 'diente', 'ajo'), 4, 8)).toBe('6 dientes de ajo')
    expect(ingredientLine(ing('1 ½ vasos de leche', 1.5, 'vaso', 'leche'), 4, 2)).toBe('¾ vaso de leche')
    expect(ingredientLine(ing('2 huevos', 2, '', 'huevos'), 4, 6)).toBe('3 huevos')
    expect(ingredientLine(ing('sal al gusto', null, '', 'sal'), 4, 8)).toBe('sal al gusto')
    expect(ingredientLine(ing('sal', 0, '', 'sal'), 4, 8)).toBe('sal')
  })
})
