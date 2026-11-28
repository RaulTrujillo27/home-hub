import { initials, readableTextColor } from './color'

const NEUTRAL = '#E2E8F0'
const sizes = { sm: 'size-8 text-xs', md: 'size-10 text-sm' }

type Props = {
  name: string
  /** Membership color (#RRGGBB); empty → neutral. */
  color?: string
  size?: keyof typeof sizes
  /** Announce the name (when it is not written next to the avatar). */
  label?: boolean
}

/** Initials over the member's color, with the text color chosen for contrast. */
export function Avatar({ name, color, size = 'md', label = false }: Props) {
  const background = color || NEUTRAL
  return (
    <span
      {...(label ? { role: 'img', 'aria-label': name } : { 'aria-hidden': true })}
      className={`inline-flex shrink-0 select-none items-center justify-center rounded-full border border-slate-200 font-semibold ${sizes[size]}`}
      style={{ backgroundColor: background, color: readableTextColor(background) }}
    >
      {initials(name)}
    </span>
  )
}
