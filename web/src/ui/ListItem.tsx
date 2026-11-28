import type { LiHTMLAttributes, ReactNode } from 'react'

type Props = Omit<LiHTMLAttributes<HTMLLIElement>, 'title'> & {
  title: ReactNode
  description?: ReactNode
  leading?: ReactNode
  trailing?: ReactNode
}

/** Row of a list: optional icon/avatar, title and description, and actions. */
export function ListItem({ title, description, leading, trailing, className = '', ...li }: Props) {
  return (
    <li className={`flex min-h-14 items-center gap-3 rounded-2xl border border-slate-200 bg-white p-3 ${className}`} {...li}>
      {leading}
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <p className="break-words font-semibold">{title}</p>
        {description && <div className="text-sm text-slate-600">{description}</div>}
      </div>
      {trailing && <div className="flex shrink-0 items-center gap-2">{trailing}</div>}
    </li>
  )
}
