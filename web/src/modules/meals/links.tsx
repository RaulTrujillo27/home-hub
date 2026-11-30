import type { AnchorHTMLAttributes, MouseEvent } from 'react'
import { mealsPath, recipesPath, useGoTo } from './paths'

type Props = AnchorHTMLAttributes<HTMLAnchorElement> & { href: string }

/** A real link (open in a new tab works) that navigates inside the app on a plain click. */
export function MealsLink({ href, onClick, ...rest }: Props) {
  const goTo = useGoTo()
  function click(e: MouseEvent<HTMLAnchorElement>) {
    onClick?.(e)
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    e.preventDefault()
    goTo(href)
  }
  return <a href={href} onClick={click} {...rest} />
}

const tabCls =
  'flex min-h-11 items-center justify-center rounded-xl px-2 font-semibold text-slate-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 aria-[current=page]:bg-white aria-[current=page]:text-brand-700 aria-[current=page]:shadow'

/** Menú / Recetas. */
export function SectionNav({ householdId, current }: { householdId: string; current: 'menu' | 'recipes' }) {
  return (
    <nav aria-label="Secciones del menú" className="grid grid-cols-2 gap-1 rounded-2xl bg-slate-100 p-1">
      <MealsLink href={mealsPath(householdId)} aria-current={current === 'menu' ? 'page' : undefined} className={tabCls}>
        Menú
      </MealsLink>
      <MealsLink href={recipesPath(householdId)} aria-current={current === 'recipes' ? 'page' : undefined} className={tabCls}>
        Recetas
      </MealsLink>
    </nav>
  )
}
