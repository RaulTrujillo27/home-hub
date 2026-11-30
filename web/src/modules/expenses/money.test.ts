import { centsToInput, currencySymbol, formatMoney, parseAmount, percentOf } from './money'

describe('parseAmount: texto → céntimos sin float', () => {
  it.each([
    ['12,5', 1250],
    ['12,50', 1250],
    ['0,01', 1],
    ['1.234,56', 123456],
    ['1234,56', 123456],
    ['45', 4500],
    [' 45,20 ', 4520],
    ['12.5', 1250],
    ['12.50', 1250],
    ['1.234', 123400],
    ['999.999,99', 99999999],
    ['0,1', 10],
    ['0,10', 10],
    ['  7 ', 700],
    ['1 234,56', 123456],
  ])('«%s» → %i', (text, cents) => {
    expect(parseAmount(text)).toEqual({ cents })
  })

  it.each([
    ['', 'Escribe el importe.'],
    ['   ', 'Escribe el importe.'],
    ['12,345', 'El importe admite como máximo 2 decimales.'],
    ['0', 'El importe debe ser mayor que 0.'],
    ['0,00', 'El importe debe ser mayor que 0.'],
    ['-3', 'El importe debe ser mayor que 0.'],
    ['-3,50', 'El importe debe ser mayor que 0.'],
    ['abc', 'Escribe un importe válido, por ejemplo 12,50.'],
    ['12a', 'Escribe un importe válido, por ejemplo 12,50.'],
    ['1,2,3', 'Escribe un importe válido, por ejemplo 12,50.'],
    ['1.23.4', 'Escribe un importe válido, por ejemplo 12,50.'],
    ['12.34,5.6', 'Escribe un importe válido, por ejemplo 12,50.'],
    ['1e3', 'Escribe un importe válido, por ejemplo 12,50.'],
    ['+5', 'Escribe un importe válido, por ejemplo 12,50.'],
    [',5', 'Escribe un importe válido, por ejemplo 12,50.'],
    ['1.000.000', 'El importe no puede superar 999.999,99.'],
    ['1000000,00', 'El importe no puede superar 999.999,99.'],
    ['99999999999999999999', 'El importe no puede superar 999.999,99.'],
  ])('«%s» → error «%s»', (text, error) => {
    expect(parseAmount(text)).toEqual({ error })
  })
})

describe('formatMoney: céntimos → texto en la moneda de la casa', () => {
  it.each([
    [123456, 'EUR', '1.234,56 €'],
    [4520, 'EUR', '45,20 €'],
    [1, 'EUR', '0,01 €'],
    [0, 'EUR', '0,00 €'],
    [99999999, 'EUR', '999.999,99 €'],
    [150, 'USD', '1,50 US$'],
  ])('%i %s → %s', (cents, currency, text) => {
    expect(formatMoney(cents, currency).replace(/\s/g, ' ')).toBe(text)
  })

  it('una moneda desconocida no rompe: muestra el código', () => {
    expect(formatMoney(150, '??').replace(/\s/g, ' ')).toBe('1,50 ??')
  })

  it('el símbolo de la moneda para la etiqueta del importe', () => {
    expect(currencySymbol('EUR')).toBe('€')
  })

  it('centsToInput da el texto editable sin separador de miles', () => {
    expect(centsToInput(123456)).toBe('1234,56')
    expect(centsToInput(5)).toBe('0,05')
    expect(centsToInput(4500)).toBe('45,00')
  })

  it('percentOf redondea a entero y nunca muestra 0 % para un importe positivo', () => {
    expect(percentOf(1, 3)).toBe(33)
    expect(percentOf(2, 3)).toBe(67)
    expect(percentOf(1, 1000)).toBe(1)
    expect(percentOf(0, 10)).toBe(0)
    expect(percentOf(5, 0)).toBe(0)
  })
})
