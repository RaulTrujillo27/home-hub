import { modules } from './index'
import { RESERVED_MODULE_IDS, activityKey, moduleKey } from './contract'

describe('registro de módulos del frontend', () => {
  it('ids únicos, en minúsculas y que no chocan con rutas del núcleo', () => {
    const ids = modules.map((m) => m.id)
    expect(new Set(ids).size).toBe(ids.length)
    for (const id of ids) {
      expect(id).toMatch(/^[a-z][a-z0-9_]*$/)
      expect(RESERVED_MODULE_IDS).not.toContain(id)
    }
  })

  it('el Tablón está registrado con su manifiesto completo', () => {
    const board = modules.find((m) => m.id === 'board')
    expect(board).toMatchObject({ name: 'Tablón', dependencies: [] })
    expect(board?.Widget).toBeDefined()
    expect(board?.description).toBeTruthy()
  })

  it('las claves de query de un módulo y de la actividad van bajo su casa', () => {
    expect(moduleKey('h1', 'board', 'notes')).toEqual(['household', 'h1', 'board', 'notes'])
    expect(activityKey('h1')).toEqual(['household', 'h1', 'activity'])
  })
})
