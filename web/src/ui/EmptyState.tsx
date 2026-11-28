import type { ReactNode } from 'react'

type Props = {
  title: string
  icon?: string
  /** Heading level inside the page (2 by default; 1 when it is the whole page). */
  level?: 1 | 2 | 3
  action?: ReactNode
  children?: ReactNode
}

/** "Nothing here yet" with what to do next. */
export function EmptyState({ title, icon, level = 2, action, children }: Props) {
  const Heading = (['h1', 'h2', 'h3'] as const)[level - 1]!
  return (
    <div className="flex flex-col items-center gap-3 rounded-2xl border border-dashed border-slate-300 bg-white p-6 text-center">
      {icon && <span aria-hidden="true" className="text-4xl">{icon}</span>}
      <Heading className="text-lg font-semibold">{title}</Heading>
      {children && <div className="text-slate-600">{children}</div>}
      {action}
    </div>
  )
}
