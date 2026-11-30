// Scaling a recipe by servings in the detail view (D3). Only for display:
// nothing is saved. Quantities are worked in thousandths (the server keeps 3
// decimals) so the result never shows floating point noise. The rounding rule
// is the documented one (docs/modules/meals.md): count units round up to a
// whole number; the rest to 2 decimals, half up.

export type Ingredient = { text: string; quantity: number | null; unit: string; name: string }

// Same list as the server's IsCountUnit (meals/ingredients.go): "" = no unit ("2 huevos").
const COUNT_UNITS = new Set(['', 'ud', 'diente', 'lata', 'sobre', 'paquete', 'bote', 'rebanada', 'loncha', 'hoja', 'rama', 'manojo', 'pieza'])

export function isCountUnit(unit: string): boolean {
  return COUNT_UNITS.has(unit)
}

/** `quantity` for `to` servings of a recipe made for `from`. */
export function scaleQuantity(quantity: number, unit: string, from: number, to: number): number {
  const milli = Math.round(quantity * 1000)
  const base = from > 0 ? from : 1
  const target = to > 0 ? to : base
  if (isCountUnit(unit)) return Math.ceil((milli * target) / (base * 1000))
  // Hundredths, half up: integer numerator and denominator keep it exact enough.
  return Math.round((milli * target) / (base * 10)) / 100
}

const FRACTIONS: Record<number, string> = { 25: '¼', 50: '½', 75: '¾' }

/** Friendly quantity: "1 ½", "¾", "33,33", "300". */
export function formatQuantity(value: number): string {
  const hundredths = Math.round(value * 100)
  const whole = Math.floor(hundredths / 100)
  const rest = hundredths % 100
  const glyph = FRACTIONS[rest]
  if (glyph) return whole ? `${whole} ${glyph}` : glyph
  return formatAmount(hundredths / 100)
}

/** A quantity as the server sends it, with a decimal comma (at most 2 decimals). */
export function formatAmount(value: number): string {
  return new Intl.NumberFormat('es-ES', { maximumFractionDigits: 2, useGrouping: false }).format(value)
}

/** "dientes" for more than one; abbreviations (g, ml, ud…) never change. */
export function unitLabel(unit: string, value: number): string {
  return value > 1 && unit.length > 2 ? `${unit}s` : unit
}

const hasQuantity = (i: Ingredient) => typeof i.quantity === 'number' && i.quantity > 0

/**
 * The line to show for `to` servings: the original text when nothing changes
 * or it has no quantity (D2: the text is never lost); otherwise the scaled
 * quantity, unit and name ("300 g de harina", "3 huevos").
 */
export function ingredientLine(i: Ingredient, from: number, to: number): string {
  if (from === to || !hasQuantity(i) || !i.name) return i.text
  const value = scaleQuantity(i.quantity!, i.unit, from, to)
  const amount = formatQuantity(value)
  return i.unit ? `${amount} ${unitLabel(i.unit, value)} de ${i.name}` : `${amount} ${i.name}`
}
