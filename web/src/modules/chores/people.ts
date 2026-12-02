// Who a task or a vez falls to when it can be several people (#150). Pure:
// names come from the caller (the household's members).
import { joinList } from './repeat'

/** The people of an agenda item or a task: `assignees`, or `assignee` in the old shape; [] = anyone. */
export function peopleOf(x: { assignee: string; assignees?: string[] }): string[] {
  if (x.assignees?.length) return x.assignees
  return x.assignee ? [x.assignee] : []
}

/**
 * "Cualquiera", "Te toca a ti", "Le toca a Ana", "Te toca a ti y a Ana"
 * (you first) or "Les toca a Ana y Luis".
 */
export function whoPhrase(people: string[], me: string, name: (id: string) => string): string {
  if (!people.length) return 'Cualquiera'
  const others = people.filter((id) => id !== me).map(name)
  if (people.includes(me)) return `Te toca ${joinList(['ti', ...others].map((n) => `a ${n}`))}`
  return others.length === 1 ? `Le toca a ${others[0]}` : `Les toca a ${joinList(others)}`
}
