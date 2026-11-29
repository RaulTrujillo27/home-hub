import {
  DEFAULT_ORDER,
  findPendingDuplicate,
  formatQuantity,
  groupItems,
  matchSuggestions,
  moveCategory,
  newItemId,
  newOpId,
  normalizeOrder,
  parseQuantity,
  rebase,
  validateDraft,
  type OutboxEntry,
} from './model'
import { serverItem, SUPER_ID } from './test-helpers'

const op = (kind: OutboxEntry['kind'], target: string, fields: OutboxEntry['fields'] = {}): OutboxEntry => ({
  opId: newOpId(),
  kind,
  target,
  baseRev: 1,
  fields,
  label: '',
  queuedAt: '2026-11-28T18:05:00.000Z',
})

describe('identificadores generados en el cliente', () => {
  it('producto: 15 caracteres [a-z0-9] (formato PocketBase); operación: [A-Za-z0-9]{20}; distintos cada vez', () => {
    const ids = new Set(Array.from({ length: 200 }, newItemId))
    expect(ids.size).toBe(200)
    for (const id of ids) expect(id).toMatch(/^[a-z0-9]{15}$/)
    expect(newOpId()).toMatch(/^[A-Za-z0-9]{20}$/)
  })
})

describe('cantidad y unidad (D9)', () => {
  it.each([
    ['1,5', 1.5],
    ['2', 2],
    [' 0.25 ', 0.25],
    ['', 0],
    ['-1', null],
    ['abc', null],
    ['100000', null],
  ])('%j → %j', (raw, expected) => {
    expect(parseQuantity(raw)).toBe(expected)
  })

  it('se muestra con coma decimal y la unidad; sin cantidad solo la unidad', () => {
    expect(formatQuantity(1.5, 'kg')).toBe('1,5 kg')
    expect(formatQuantity(0, '')).toBe('')
    expect(formatQuantity(0, 'paquete')).toBe('paquete')
  })

  it('valida el borrador con mensajes en español', () => {
    const d = { name: ' ', quantity: '', unit: '', category: '' as const, note: '', list: SUPER_ID }
    expect(validateDraft(d)).toBe('Escribe el nombre del producto.')
    expect(validateDraft({ ...d, name: 'Leche', quantity: 'x' })).toMatch(/La cantidad/)
    expect(validateDraft({ ...d, name: 'Leche', quantity: '1,5', unit: 'l' })).toBeNull()
  })
})

describe('rebase: lo pendiente encima del estado del servidor', () => {
  it('aplica en orden ediciones y marcados; un borrado lo quita', () => {
    const base = serverItem('Leche', { rev: 4 })
    const v = rebase(base, [op('update', base.id, { quantity: 2 }), op('update', base.id, { checked: true })], 'u1', 'h1')
    expect(v).toMatchObject({ quantity: 2, checked: true, checked_by: 'u1', checked_at: '2026-11-28T18:05:00.000Z', rev: 4, pending: 2 })
    expect(rebase(base, [op('update', base.id, { quantity: 2 }), op('delete', base.id)], 'u1', 'h1')).toBeNull()
    expect(rebase(base, [], 'u1', 'h1')).not.toHaveProperty('pending')
  })

  it('un alta pendiente crea el producto local; si ya está en el servidor manda el servidor', () => {
    const local = rebase(null, [op('create', 'abc', { name: 'Pan', list: SUPER_ID })], 'u1', 'h1')
    expect(local).toMatchObject({ id: 'abc', name: 'Pan', household: 'h1', added_by: 'u1', rev: 0, pending: 1 })
    const server = serverItem('Pan de molde', { id: 'abc' })
    expect(rebase(server, [op('create', 'abc', { name: 'Pan' })], 'u1', 'h1')).toMatchObject({ name: 'Pan de molde' })
  })

  it('una edición de algo que ya no existe no lo resucita', () => {
    expect(rebase(null, [op('update', 'x', { quantity: 1 })], 'u1', 'h1')).toBeNull()
  })
})

describe('agrupación por categoría (D2)', () => {
  it('pendientes por categoría en el orden de la casa, sin categoría al final y marcados aparte', () => {
    const items = [
      serverItem('Lejía', { category: 'cleaning' }),
      serverItem('Manzanas', { category: 'fruit_veg' }),
      serverItem('Cosa'),
      serverItem('Yogur', { category: 'dairy_eggs', checked: true, checked_at: '2026-11-28 10:00:00.000Z' }),
      serverItem('Pan', { category: 'bakery', checked: true, checked_at: '2026-11-28 11:00:00.000Z' }),
      serverItem('Tiritas', { list: 'otra', category: 'hygiene' }),
    ]
    const order = moveCategory(DEFAULT_ORDER, DEFAULT_ORDER.indexOf('cleaning'), -1)
    const { groups, checked } = groupItems(items, SUPER_ID, ['cleaning', ...DEFAULT_ORDER.filter((c) => c !== 'cleaning')])
    expect(groups.map((g) => g.label)).toEqual(['Limpieza', 'Frutas y verduras', 'Sin categoría'])
    expect(checked.map((i) => i.name)).toEqual(['Pan', 'Yogur'])
    expect(order.indexOf('cleaning')).toBe(DEFAULT_ORDER.indexOf('cleaning') - 1)
  })

  it('un orden guardado inválido vuelve al orden por defecto', () => {
    expect(normalizeOrder(['fruit_veg'])).toEqual(DEFAULT_ORDER)
    expect(normalizeOrder([...DEFAULT_ORDER].reverse())).toEqual([...DEFAULT_ORDER].reverse())
  })
})

describe('autocompletado y duplicados', () => {
  const sug = (name: string, uses: number) => ({ id: name, name, name_key: name.toLowerCase(), category: '', unit: '', uses, last_used: '' })

  it('D8: sugiere nombres de la casa que contienen el texto, los más usados primero', () => {
    const all = [sug('Leche entera', 2), sug('Leche desnatada', 9), sug('Pan', 20)]
    expect(matchSuggestions(all, 'lech').map((s) => s.name)).toEqual(['Leche desnatada', 'Leche entera'])
    expect(matchSuggestions(all, '  ')).toEqual([])
  })

  it('D7: detecta el mismo producto pendiente en la misma lista (sin distinguir mayúsculas ni espacios)', () => {
    const items = [serverItem('Leche  Entera'), serverItem('Pan', { checked: true })]
    expect(findPendingDuplicate(items, SUPER_ID, ' leche entera')?.name).toBe('Leche  Entera')
    expect(findPendingDuplicate(items, SUPER_ID, 'pan')).toBeUndefined()
    expect(findPendingDuplicate(items, 'otra', 'leche entera')).toBeUndefined()
  })
})
