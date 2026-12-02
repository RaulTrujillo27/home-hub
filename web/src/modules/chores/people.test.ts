import { peopleOf, whoPhrase } from './people'

const names: Record<string, string> = { u1: 'Anita', u2: 'Luis', u3: 'Eva' }
const name = (id: string) => names[id] ?? 'Antiguo miembro'

describe('a quién le toca con varias personas (#150)', () => {
  it('nadie: cualquiera', () => {
    expect(whoPhrase([], 'u1', name)).toBe('Cualquiera')
  })

  it('una persona: «Te toca a ti» o «Le toca a {nombre}»', () => {
    expect(whoPhrase(['u1'], 'u1', name)).toBe('Te toca a ti')
    expect(whoPhrase(['u2'], 'u1', name)).toBe('Le toca a Luis')
  })

  it('varias: «Te toca a ti y a Luis» (tú primero) o «Les toca a Luis y Eva»', () => {
    expect(whoPhrase(['u2', 'u1'], 'u1', name)).toBe('Te toca a ti y a Luis')
    expect(whoPhrase(['u1', 'u2', 'u3'], 'u1', name)).toBe('Te toca a ti, a Luis y a Eva')
    expect(whoPhrase(['u2', 'u3'], 'u1', name)).toBe('Les toca a Luis y Eva')
    expect(whoPhrase(['u2', 'u3', 'gone'], 'u1', name)).toBe('Les toca a Luis, Eva y Antiguo miembro')
  })

  it('personas de un ítem: `assignees`, o `assignee` en la forma antigua', () => {
    expect(peopleOf({ assignee: 'u1', assignees: ['u1', 'u2'] })).toEqual(['u1', 'u2'])
    expect(peopleOf({ assignee: 'u1' })).toEqual(['u1'])
    expect(peopleOf({ assignee: '', assignees: [] })).toEqual([])
    expect(peopleOf({ assignee: '' })).toEqual([])
  })
})
