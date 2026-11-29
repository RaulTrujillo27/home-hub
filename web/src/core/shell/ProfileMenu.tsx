import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { Avatar } from '../../ui/Avatar'
import { LogoutButton } from '../auth/LogoutButton'
import { useSession } from '../auth/session'
import { useMembership } from '../households/hooks'
import { memberName } from '../households/api'

const ITEMS = '[role="menuitem"]:not([disabled])'

/**
 * Header profile menu: the avatar opens a small menu (today only "Cerrar
 * sesión"; ready for "Perfil" or "Cambiar de casa"). Focus moves to the first
 * item, arrows move between items, Escape or a click outside closes it, and
 * Escape gives focus back to the avatar button.
 */
export function ProfileMenu({ householdId }: { householdId: string }) {
  const user = useSession()
  const { mine } = useMembership(householdId)
  const name = mine ? memberName(mine) : user?.name || user?.email || ''
  const [open, setOpen] = useState(false)
  const menuId = useId()
  const button = useRef<HTMLButtonElement>(null)
  const root = useRef<HTMLDivElement>(null)
  const menu = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    menu.current?.querySelector<HTMLElement>(ITEMS)?.focus()
    const onPointerDown = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', onPointerDown)
    return () => document.removeEventListener('pointerdown', onPointerDown)
  }, [open])

  function onMenuKeyDown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault()
      setOpen(false)
      button.current?.focus()
      return
    }
    if (e.key === 'Tab') {
      setOpen(false)
      return
    }
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp' && e.key !== 'Home' && e.key !== 'End') return
    const items = Array.from(menu.current?.querySelectorAll<HTMLElement>(ITEMS) ?? [])
    if (!items.length) return
    e.preventDefault()
    const current = items.indexOf(document.activeElement as HTMLElement)
    const next =
      e.key === 'Home' ? 0
      : e.key === 'End' ? items.length - 1
      : (current + (e.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length
    items[next]!.focus()
  }

  return (
    <div ref={root} className="relative">
      <button
        ref={button}
        type="button"
        aria-label="Menú de perfil"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? menuId : undefined}
        onClick={() => setOpen((o) => !o)}
        className="flex size-11 items-center justify-center rounded-full outline-none focus-visible:ring-2 focus-visible:ring-brand-600 active:bg-slate-100"
      >
        <Avatar name={name || '?'} color={mine?.color} />
      </button>
      {open && (
        <div
          ref={menu}
          id={menuId}
          role="menu"
          aria-label="Menú de perfil"
          onKeyDown={onMenuKeyDown}
          className="absolute right-0 top-full z-20 mt-1 flex w-56 flex-col gap-2 rounded-2xl border border-slate-200 bg-white p-2 shadow-lg"
        >
          {name && <p role="none" className="break-words px-3 pt-1 text-sm font-semibold text-slate-700">{name}</p>}
          <LogoutButton role="menuitem" variant="ghost" className="w-full px-3 text-left" />
        </div>
      )}
    </div>
  )
}
