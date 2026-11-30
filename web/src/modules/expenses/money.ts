// Money in the expenses module is always an integer number of cents of the
// household currency (D11). Text ↔ cents never goes through decimal floats:
// the digits are parsed as integers and joined with integer arithmetic.

/** 999.999,99, the server maximum. */
export const MAX_CENTS = 99_999_999

const EMPTY = 'Escribe el importe.'
const INVALID = 'Escribe un importe válido, por ejemplo 12,50.'
const DECIMALS = 'El importe admite como máximo 2 decimales.'
const NOT_POSITIVE = 'El importe debe ser mayor que 0.'
const TOO_BIG = 'El importe no puede superar 999.999,99.'

export type ParsedAmount = { cents: number } | { error: string }

// Thousands grouped with dots: "1.234" or "12.345.678" (first group 1-3 digits, then groups of 3).
const GROUPED = /^\d{1,3}(\.\d{3})+$/

/**
 * Spanish amount text → cents. Comma is the decimal separator and dots group
 * thousands ("1.234,56"); without a comma, a single dot followed by 1–2
 * digits is a decimal point too ("12.5", as some decimal keyboards type it).
 */
export function parseAmount(text: string): ParsedAmount {
  const s = text.replace(/\s/g, '')
  if (!s) return { error: EMPTY }
  if (/^-\d/.test(s)) return { error: NOT_POSITIVE }

  let whole: string
  let fraction = ''
  const comma = s.split(',')
  if (comma.length > 2) return { error: INVALID }
  if (comma.length === 2) {
    whole = comma[0]!
    fraction = comma[1]!
    if (!/^\d+$/.test(fraction)) return { error: INVALID }
  } else if (/^\d+\.\d{1,2}$/.test(s)) {
    ;[whole, fraction] = s.split('.') as [string, string]
  } else {
    whole = s
  }
  if (GROUPED.test(whole)) whole = whole.replace(/\./g, '')
  if (!/^\d+$/.test(whole)) return { error: INVALID }
  if (fraction.length > 2) return { error: DECIMALS }

  const digits = whole.replace(/^0+(?=\d)/, '')
  if (digits.length > 6) return { error: TOO_BIG }
  const cents = Number.parseInt(digits, 10) * 100 + Number.parseInt(fraction.padEnd(2, '0'), 10)
  if (cents <= 0) return { error: NOT_POSITIVE }
  if (cents > MAX_CENTS) return { error: TOO_BIG }
  return { cents }
}

/** Integer split of non-negative cents: [whole units, cents 0–99]. */
function split(cents: number): [number, number] {
  const rest = cents % 100
  return [(cents - rest) / 100, rest]
}

/** Cents → editable text without grouping: 123456 → "1234,56". */
export function centsToInput(cents: number): string {
  const [whole, rest] = split(Math.abs(cents))
  return `${whole},${String(rest).padStart(2, '0')}`
}

const formatters = new Map<string, Intl.NumberFormat | null>()

function formatterFor(currency: string): Intl.NumberFormat | null {
  if (!formatters.has(currency)) {
    try {
      formatters.set(
        currency,
        new Intl.NumberFormat('es-ES', { style: 'currency', currency, useGrouping: true, minimumFractionDigits: 2, maximumFractionDigits: 2 }),
      )
    } catch {
      formatters.set(currency, null)
    }
  }
  return formatters.get(currency) ?? null
}

/**
 * Cents → "1.234,56 €" in the household currency. Intl only formats the
 * whole units (an integer, as BigInt); the two cent digits are put in its
 * fraction slot, so no decimal float is involved. Non-negative amounts; a
 * difference is shown as its absolute value with words.
 */
export function formatMoney(cents: number, currency: string): string {
  const [whole, rest] = split(Math.abs(cents))
  const sign = cents < 0 ? '-' : ''
  const fraction = String(rest).padStart(2, '0')
  const nf = formatterFor(currency)
  if (!nf) {
    const grouped = new Intl.NumberFormat('es-ES', { useGrouping: true }).format(BigInt(whole))
    return `${sign}${grouped},${fraction} ${currency}`
  }
  const text = nf
    .formatToParts(BigInt(whole))
    .map((p) => (p.type === 'fraction' ? fraction : p.value))
    .join('')
  return `${sign}${text}`
}

/** The currency sign for the amount label ("€"); the code when unknown. */
export function currencySymbol(currency: string): string {
  return formatterFor(currency)?.formatToParts(0).find((p) => p.type === 'currency')?.value ?? currency
}

/** Share of `part` in `total` as a whole percentage, for display; never "0 %" for a positive part. */
export function percentOf(part: number, total: number): number {
  if (total <= 0 || part <= 0) return 0
  return Math.max(1, Math.round((part * 100) / total))
}
