/** "2026-11-28 23:30:00.000Z" (PocketBase, UTC) → ISO string; '' when invalid. */
export function toIsoUtc(value: string): string {
  const d = value ? new Date(value.replace(' ', 'T')) : null
  return d && !Number.isNaN(d.getTime()) ? d.toISOString() : ''
}

function formatter(timeZone: string): Intl.DateTimeFormat {
  const options: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' }
  try {
    return new Intl.DateTimeFormat('es-ES', { ...options, timeZone })
  } catch {
    // Unknown zone (data from an older client): show UTC rather than fail.
    return new Intl.DateTimeFormat('es-ES', { ...options, timeZone: 'UTC' })
  }
}

/** Day and time of a UTC date in the household's time zone ("28 nov, 18:30"). */
export function formatDateTime(value: string, timeZone: string): string {
  const iso = toIsoUtc(value)
  return iso ? formatter(timeZone).format(new Date(iso)) : ''
}
