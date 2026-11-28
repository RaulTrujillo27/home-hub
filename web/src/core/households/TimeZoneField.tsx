import { Field, Select } from '../../ui/form'

const timeZones = typeof Intl.supportedValuesOf === 'function' ? Intl.supportedValuesOf('timeZone') : []

/** IANA time zone picker; falls back to a text field where the browser can't list zones. */
export function TimeZoneField({ value, onChange }: { value: string; onChange: (e: { target: { value: string } }) => void }) {
  if (timeZones.length === 0) return <Field label="Zona horaria" hint="Por ejemplo, Europe/Madrid" value={value} onChange={onChange} />
  const zones = timeZones.includes(value) ? timeZones : [value, ...timeZones]
  return (
    <Select label="Zona horaria" value={value} onChange={onChange}>
      {zones.map((z) => <option key={z}>{z}</option>)}
    </Select>
  )
}
