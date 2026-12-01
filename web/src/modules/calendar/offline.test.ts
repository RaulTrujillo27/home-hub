import 'fake-indexeddb/auto'
import Dexie from 'dexie'
import { pb } from '../../lib/pb'
import { apiError, signIn } from '../../test/utils'
import type { OccurrenceList } from './api'
import {
  ageLabel, calendarDbName, deleteCalendarDb, isNetworkError, isUnreachable, readRange, readRecord, saveRange, saveRecord, withDeviceCopy,
  withDeviceRecord,
} from './offline'

const NOW = new Date('2026-12-01T10:00:00Z').getTime()

const occ = (event: string, day: string, exception = '') => ({
  event, day, start: `${day} 09:00:00.000Z`, end: `${day} 10:00:00.000Z`, all_day: false, title: `Evento ${event}`, color: 'blue' as const,
  members: [], location: '', has_notes: false, reminder: 'none' as const, recurring: false, exception, days: [day],
})
const list = (from: string, to: string, items = [occ('e1', from)], today = '2026-12-01'): OccurrenceList => ({
  from, to, today, timezone: 'Europe/Madrid', truncated: false, items,
})

async function dbNames() {
  return (await Dexie.getDatabaseNames()).sort()
}

afterEach(async () => {
  vi.restoreAllMocks()
  pb.authStore.clear()
  for (const name of await Dexie.getDatabaseNames()) await Dexie.delete(name)
})

describe('base por usuario y casa', () => {
  it('se llama hub-calendar-<usuario>-<casa>', () => {
    expect(calendarDbName('u1', 'h1')).toBe('hub-calendar-u1-h1')
  })

  it('guarda y lee un rango ya visto con su fecha', async () => {
    await saveRange('u1', 'h1', list('2026-12-01', '2026-12-02'), NOW)
    expect(await dbNames()).toEqual(['hub-calendar-u1-h1'])
    const saved = await readRange('u1', 'h1', '2026-12-01', '2026-12-02')
    expect(saved?.savedAt).toBe(NOW)
    expect(saved?.data.items.map((i) => i.event)).toEqual(['e1'])
    // Another user or household never reads it.
    expect(await readRange('u2', 'h1', '2026-12-01', '2026-12-02')).toBeNull()
    expect(await readRange('u1', 'h2', '2026-12-01', '2026-12-02')).toBeNull()
  })

  it('un rango contenido en otro ya visto sale de ese (solo lo que se solapa)', async () => {
    await saveRange('u1', 'h1', list('2026-11-30', '2027-01-10', [occ('a', '2026-11-30'), occ('b', '2026-12-02'), occ('c', '2026-12-20')]), NOW)
    const saved = await readRange('u1', 'h1', '2026-12-01', '2026-12-02')
    expect(saved?.data).toMatchObject({ from: '2026-12-01', to: '2026-12-02' })
    expect(saved?.data.items.map((i) => i.event)).toEqual(['b'])
    expect(await readRange('u1', 'h1', '2027-01-05', '2027-01-20')).toBeNull()
  })

  it('poda a hoy ± 3 meses: lo antiguo se borra y lo lejano no se guarda', async () => {
    await saveRange('u1', 'h1', list('2026-08-01', '2026-08-20', [occ('old', '2026-08-01')], '2026-09-01'), NOW - 1)
    await saveRange('u1', 'h1', list('2026-12-01', '2026-12-31'), NOW)
    expect(await readRange('u1', 'h1', '2026-08-01', '2026-08-20')).toBeNull()
    await saveRange('u1', 'h1', list('2027-06-01', '2027-06-30'), NOW)
    expect(await readRange('u1', 'h1', '2027-06-01', '2027-06-30')).toBeNull()
    expect(await readRange('u1', 'h1', '2026-12-01', '2026-12-31')).not.toBeNull()
  })

  it('guarda los detalles abiertos y poda los que ya no salen en ningún rango', async () => {
    await saveRange('u1', 'h1', list('2026-12-01', '2026-12-31', [occ('e1', '2026-12-01', 'x1')]), NOW)
    await saveRecord('u1', 'h1', 'event', { id: 'e1', title: 'Médico' }, NOW)
    await saveRecord('u1', 'h1', 'exception', { id: 'x1', notes: 'Ayunas' }, NOW)
    await saveRecord('u1', 'h1', 'event', { id: 'e9', title: 'Viejo' }, NOW)
    expect(await readRecord('u1', 'h1', 'event', 'e1')).toEqual({ savedAt: NOW, data: { id: 'e1', title: 'Médico' } })
    await saveRange('u1', 'h1', list('2026-12-01', '2026-12-31', [occ('e1', '2026-12-01', 'x1')]), NOW)
    expect(await readRecord('u1', 'h1', 'event', 'e9')).toBeNull()
    expect(await readRecord('u1', 'h1', 'exception', 'x1')).not.toBeNull()
  })

  it('deleteCalendarDb borra solo la base de esa casa', async () => {
    await saveRange('u1', 'h1', list('2026-12-01', '2026-12-02'), NOW)
    await saveRange('u1', 'h2', list('2026-12-01', '2026-12-02'), NOW)
    await deleteCalendarDb('u1', 'h1')
    expect(await dbNames()).toEqual(['hub-calendar-u1-h2'])
  })

  it('al cambiar de sesión se borran las bases del usuario anterior', async () => {
    signIn({ id: 'u1' })
    await saveRange('u1', 'h1', list('2026-12-01', '2026-12-02'), NOW)
    await saveRange('u1', 'h2', list('2026-12-01', '2026-12-02'), NOW)
    pb.authStore.clear()
    await vi.waitFor(async () => expect(await dbNames()).toEqual([]))
  })
})

describe('«Datos de hace X»', () => {
  it.each([
    [10_000, 'Datos de hace un momento'],
    [60_000, 'Datos de hace 1 minuto'],
    [5 * 60_000, 'Datos de hace 5 minutos'],
    [60 * 60_000, 'Datos de hace 1 hora'],
    [3 * 60 * 60_000, 'Datos de hace 3 horas'],
    [24 * 60 * 60_000, 'Datos de hace 1 día'],
    [4 * 24 * 60 * 60_000, 'Datos de hace 4 días'],
  ])('%i ms → %s', (ago, text) => {
    expect(ageLabel(NOW - ago, NOW)).toBe(text)
  })
})

describe('lectura con copia en el dispositivo', () => {
  beforeEach(() => signIn({ id: 'u1' }))

  it('solo un fallo de red (estado 0) es «sin conexión»', () => {
    expect(isNetworkError(apiError(0, 'Failed to fetch'))).toBe(true)
    expect(isNetworkError(apiError(403, 'No'))).toBe(false)
    expect(isNetworkError(new Error('x'))).toBe(false)
  })

  it('con red devuelve el servidor y refresca la copia', async () => {
    const data = await withDeviceCopy('h1', '2026-12-01', '2026-12-02', async () => list('2026-12-01', '2026-12-02'))
    expect(data.fromDevice).toBeUndefined()
    expect(isUnreachable('h1')).toBe(false)
    expect(await readRange('u1', 'h1', '2026-12-01', '2026-12-02')).not.toBeNull()
  })

  it('sin red lee la copia (con su fecha) y marca la casa como sin conexión', async () => {
    await saveRange('u1', 'h1', list('2026-12-01', '2026-12-02'), NOW)
    const data = await withDeviceCopy('h1', '2026-12-01', '2026-12-02', async () => {
      throw apiError(0, 'Failed to fetch')
    })
    expect(data.fromDevice).toBe(NOW)
    expect(data.items).toHaveLength(1)
    expect(isUnreachable('h1')).toBe(true)
    await withDeviceCopy('h1', '2026-12-01', '2026-12-02', async () => list('2026-12-01', '2026-12-02'))
    expect(isUnreachable('h1')).toBe(false)
  })

  it('sin red y sin copia, el error sigue', async () => {
    const err = apiError(0, 'Failed to fetch')
    await expect(withDeviceCopy('h1', '2026-12-01', '2026-12-02', async () => {
      throw err
    })).rejects.toBe(err)
  })

  it('un 403 borra la base de esa casa y el error sigue', async () => {
    await saveRange('u1', 'h1', list('2026-12-01', '2026-12-02'), NOW)
    await saveRange('u1', 'h2', list('2026-12-01', '2026-12-02'), NOW)
    await expect(withDeviceCopy('h1', '2026-12-01', '2026-12-02', async () => {
      throw apiError(403, 'El módulo no está activo en esta casa.')
    })).rejects.toMatchObject({ status: 403 })
    expect(await dbNames()).toEqual(['hub-calendar-u1-h2'])
  })

  it('un error del servidor (500) nunca lee la copia', async () => {
    await saveRange('u1', 'h1', list('2026-12-01', '2026-12-02'), NOW)
    await expect(withDeviceCopy('h1', '2026-12-01', '2026-12-02', async () => {
      throw apiError(500, 'boom')
    })).rejects.toMatchObject({ status: 500 })
  })

  it('el detalle: se guarda al verlo, se lee sin red y un 404 lo olvida', async () => {
    await withDeviceRecord('h1', 'event', 'e1', async () => ({ id: 'e1', title: 'Médico' }))
    const offline = await withDeviceRecord<{ id: string; title: string }>('h1', 'event', 'e1', async () => {
      throw apiError(0, 'Failed to fetch')
    })
    expect(offline).toMatchObject({ id: 'e1', title: 'Médico' })
    expect(offline.fromDevice).toEqual(expect.any(Number))
    await expect(withDeviceRecord('h1', 'event', 'e1', async () => {
      throw apiError(404, "The requested resource wasn't found.")
    })).rejects.toMatchObject({ status: 404 })
    expect(await readRecord('u1', 'h1', 'event', 'e1')).toBeNull()
  })
})
