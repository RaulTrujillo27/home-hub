import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { modules } from '../../modules/index'
import { Button } from '../../ui/Button'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { expectedMessage } from '../auth/errors'
import { useSession } from '../auth/session'
import { IosSteps } from '../pwa/IosSteps'
import { pushKeys, sendTestPush, setPreference, type PushPreference } from './api'
import { disablePush, enablePush, requestPushPermission, type DeviceState } from './device'
import { pushConfigQuery, pushDeviceQuery, pushPreferencesQuery } from './hooks'
import { PushDeviceError, pushPlatform } from './platform'

const card = 'flex flex-col gap-4 rounded-2xl border border-slate-200 bg-white p-4'
const DEVICE_FAILED = 'No se han podido cambiar los avisos en este dispositivo. Inténtalo de nuevo en un momento.'
const DISMISSED = 'No has dado permiso. Pulsa «Activar en este dispositivo» cuando quieras.'

/** Inline text for an expected error; null for an unexpected one (it goes to the ErrorBoundary). */
function pushMessage(err: unknown): string | null {
  if (err instanceof PushDeviceError) return DEVICE_FAILED
  return expectedMessage(err, { hub: true })
}

const isUnexpected = (err: unknown) => pushMessage(err) === null

/**
 * "Avisos" in Mi perfil (D1, D11): push on this device and, for the person
 * in all their households, which notice types they want.
 */
export function NoticesSection() {
  const user = useSession()!
  // Fixed for the page's life: installing the app opens a new one.
  const [support] = useState(() => pushPlatform().support())
  return (
    <section aria-labelledby="notices-title" className={card}>
      <div>
        <h2 id="notices-title" className="text-lg font-semibold">Avisos</h2>
        <p className="text-sm text-slate-600">Notificaciones de tus casas en este dispositivo.</p>
      </div>
      {support === 'unsupported' && (
        <p className="text-slate-700">
          Este navegador no admite avisos. Usa Chrome, Edge o Firefox, o la app instalada en el iPhone.
        </p>
      )}
      {support === 'ios-install' && (
        <div className="flex flex-col gap-2 text-slate-700">
          <p>En iPhone y iPad los avisos solo llegan a la app instalada. Instálala desde Safari:</p>
          <IosSteps />
          <p>Después abre Hub Familiar desde la pantalla de inicio y vuelve aquí para activarlos.</p>
        </div>
      )}
      {support === 'supported' && <SupportedNotices userId={user.id} />}
    </section>
  )
}

function SupportedNotices({ userId }: { userId: string }) {
  const config = useQuery(pushConfigQuery(userId))
  if (config.isPending) return <Skeleton label="Cargando los avisos…" lines={2} />
  if (config.isError) return <ErrorState message={expectedMessage(config.error, { hub: true })} onRetry={() => void config.refetch()} />
  if (!config.data.enabled) {
    return <p className="text-slate-700">Los avisos no están configurados en este servidor. Pide a quien administra Hub Familiar que los active.</p>
  }
  return (
    <>
      <DeviceNotices userId={userId} publicKey={config.data.publicKey} />
      <Preferences userId={userId} />
    </>
  )
}

function DeviceNotices({ userId, publicKey }: { userId: string; publicKey: string }) {
  const qc = useQueryClient()
  const device = useQuery(pushDeviceQuery(userId))
  const [note, setNote] = useState('')
  const setState = (state: DeviceState) => qc.setQueryData(pushKeys.device(userId), state)
  const activate = useMutation({
    mutationFn: (permission: ReturnType<typeof requestPushPermission>) => enablePush(permission, publicKey),
    onSuccess: (state) => {
      setState(state)
      setNote(state === 'off' ? DISMISSED : 'Listo. Comprueba que llegan con «Enviar aviso de prueba».')
    },
    throwOnError: isUnexpected,
  })
  const deactivate = useMutation({
    mutationFn: disablePush,
    onSuccess: (state) => {
      setState(state)
      setNote('Avisos desactivados en este dispositivo.')
    },
    throwOnError: isUnexpected,
  })
  const test = useMutation({
    mutationFn: sendTestPush,
    onSuccess: ({ sent }) =>
      setNote(sent > 0 ? 'Aviso de prueba enviado: llegará en unos segundos.' : 'No se ha podido entregar el aviso de prueba. Desactiva los avisos y vuelve a activarlos.'),
    throwOnError: isUnexpected,
  })
  const busy = activate.isPending || deactivate.isPending || test.isPending
  const error = pushMessage(activate.error ?? deactivate.error ?? test.error)

  function start(run: () => void) {
    setNote('')
    for (const m of [activate, deactivate, test]) m.reset()
    run()
  }

  if (device.isPending) return <Skeleton label="Comprobando este dispositivo…" lines={1} />
  if (device.isError) return <ErrorState message={pushMessage(device.error) ?? DEVICE_FAILED} onRetry={() => void device.refetch()} />

  return (
    <div className="flex flex-col gap-3">
      {device.data === 'denied' && (
        <div className="flex flex-col gap-2 text-slate-700">
          <p className="font-medium text-slate-900">Los avisos están bloqueados en este dispositivo.</p>
          <p>Para desbloquearlos:</p>
          <ul className="list-disc space-y-1 pl-5">
            <li>
              En el navegador: toca el candado o el icono de ajustes junto a la dirección, entra en <strong>Notificaciones</strong> y elige <strong>Permitir</strong>.
            </li>
            <li>
              En la app instalada: abre los <strong>Ajustes</strong> del móvil, busca <strong>Hub Familiar</strong> y permite las notificaciones.
            </li>
          </ul>
          <p>Después vuelve a esta pantalla.</p>
        </div>
      )}
      {device.data === 'off' && (
        <>
          <p className="text-slate-700">Recibe aquí los avisos de tus casas aunque la app esté cerrada.</p>
          <Button disabled={busy} onClick={() => start(() => activate.mutate(requestPushPermission()))}>
            {activate.isPending ? 'Activando…' : 'Activar en este dispositivo'}
          </Button>
        </>
      )}
      {device.data === 'on' && (
        <>
          <p className="font-medium text-brand-700">Activados en este dispositivo.</p>
          <div className="flex flex-wrap gap-2">
            <Button variant="secondary" disabled={busy} onClick={() => start(() => test.mutate())}>
              {test.isPending ? 'Enviando…' : 'Enviar aviso de prueba'}
            </Button>
            <Button variant="ghost" disabled={busy} onClick={() => start(() => deactivate.mutate())}>
              {deactivate.isPending ? 'Desactivando…' : 'Desactivar en este dispositivo'}
            </Button>
          </div>
        </>
      )}
      {error ? (
        <p role="alert" className="text-sm font-medium text-red-700">{error}</p>
      ) : (
        <p role="status" className="text-sm font-medium text-slate-700">{note}</p>
      )}
    </div>
  )
}

function moduleName(id: string): string {
  return modules.find((m) => m.id === id)?.name ?? id
}

/** One switch per notice type (D1: per person, for all their households and devices). */
function Preferences({ userId }: { userId: string }) {
  const qc = useQueryClient()
  const prefs = useQuery(pushPreferencesQuery(userId))
  const toggle = useMutation({
    mutationFn: ({ type, enabled }: { type: string; enabled: boolean }) => setPreference(type, enabled),
    onSuccess: (types) => qc.setQueryData(pushKeys.preferences(userId), types),
    throwOnError: isUnexpected,
  })

  if (prefs.isPending) return <Skeleton label="Cargando los tipos de aviso…" lines={2} />
  if (prefs.isError) return <ErrorState message={expectedMessage(prefs.error, { hub: true })} onRetry={() => void prefs.refetch()} />
  if (prefs.data.length === 0) {
    return (
      <p className="text-slate-700">
        Aún no hay avisos que elegir: llegan del calendario, las tareas y la lista de la compra cuando alguna de tus casas los usa.
      </p>
    )
  }

  const groups = new Map<string, PushPreference[]>()
  for (const p of prefs.data) groups.set(p.module, [...(groups.get(p.module) ?? []), p])
  const error = pushMessage(toggle.error)

  return (
    <fieldset className="flex flex-col gap-3">
      <legend className="font-medium text-slate-900">Qué avisos quieres recibir</legend>
      <p className="-mt-2 text-sm text-slate-600">Vale para todas tus casas y tus dispositivos.</p>
      {[...groups].map(([module, items]) => (
        <div key={module} className="flex flex-col">
          <h3 className="text-sm font-semibold text-slate-600">{moduleName(module)}</h3>
          {items.map((p) => (
            <label
              key={p.type}
              className="flex min-h-11 items-center justify-between gap-3 rounded-xl has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-brand-600"
            >
              <span className="min-w-0 break-words text-slate-800">{p.label}</span>
              <input
                type="checkbox"
                role="switch"
                checked={p.enabled}
                disabled={toggle.isPending}
                onChange={() => {
                  toggle.reset()
                  toggle.mutate({ type: p.type, enabled: !p.enabled })
                }}
                className="size-6 shrink-0 accent-brand-600 outline-none"
              />
            </label>
          ))}
        </div>
      ))}
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
    </fieldset>
  )
}
