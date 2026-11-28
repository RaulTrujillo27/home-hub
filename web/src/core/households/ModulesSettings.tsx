import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { activityKey, type HubModule } from '../../modules/contract'
import { modules } from '../../modules/index'
import { Button } from '../../ui/Button'
import { ErrorState } from '../../ui/ErrorState'
import { ListItem } from '../../ui/ListItem'
import { Sheet } from '../../ui/Sheet'
import { Skeleton } from '../../ui/Skeleton'
import { expectedMessage, isUnexpected } from '../auth/errors'
import { catalog, householdModulesQuery, setModuleEnabled, togglePlan, type ModuleItem } from '../shell/modules'
import { keys } from './api'

type Target = { module: HubModule; enable: boolean }

/** "Módulos" in the household settings (owner or platform admin; the server enforces it). */
export function ModulesSettings({ householdId }: { householdId: string }) {
  const q = useQuery(householdModulesQuery(householdId))
  const [target, setTarget] = useState<Target | null>(null)
  const [done, setDone] = useState('')

  return (
    <section aria-labelledby="modules-title" className="flex flex-col gap-3">
      <h2 id="modules-title" className="text-lg font-semibold">Módulos</h2>
      <p className="text-slate-600">Elige qué apps usa esta casa. Todos los miembros las verán en el panel y en la barra de abajo.</p>
      {q.isPending && <Skeleton label="Cargando los módulos…" />}
      {q.isError && <ErrorState message={expectedMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />}
      {done && <p role="status" className="text-sm text-slate-700">{done}</p>}
      {q.data && (
        <ul className="flex flex-col gap-2">
          {catalog(q.data, modules).map(({ module: m, item }) => (
            <ListItem
              key={m.id}
              leading={<span aria-hidden="true" className="text-2xl">{m.icon}</span>}
              title={m.name}
              description={
                <>
                  <p>{m.description}</p>
                  <p className={item.enabled ? 'font-medium text-brand-700' : ''}>{item.enabled ? 'Activado' : 'Desactivado'}</p>
                </>
              }
              trailing={
                <Button
                  variant={item.enabled ? 'secondary' : 'primary'}
                  aria-label={`${item.enabled ? 'Desactivar' : 'Activar'} ${m.name}`}
                  onClick={() => {
                    setDone('')
                    setTarget({ module: m, enable: !item.enabled })
                  }}
                  className="px-3"
                >
                  {item.enabled ? 'Desactivar' : 'Activar'}
                </Button>
              }
            />
          ))}
        </ul>
      )}
      {target && q.data && (
        <ToggleSheet
          householdId={householdId}
          target={target}
          items={q.data}
          onClose={() => setTarget(null)}
          onDone={(message) => {
            setTarget(null)
            setDone(message)
          }}
        />
      )}
    </section>
  )
}

type SheetProps = { householdId: string; target: Target; items: ModuleItem[]; onClose: () => void; onDone: (message: string) => void }

function ToggleSheet({ householdId, target: { module: m, enable }, items, onClose, onDone }: SheetProps) {
  const qc = useQueryClient()
  const plan = togglePlan(m.id, enable, items, modules)
  const save = useMutation({
    mutationFn: () => setModuleEnabled(householdId, m.id, enable),
    onSuccess: (updated) => {
      qc.setQueryData(keys.modules(householdId), updated)
      void qc.invalidateQueries({ queryKey: activityKey(householdId) })
      onDone(`${m.name} ${enable ? 'activado' : 'desactivado'}.`)
    },
    throwOnError: (e) => isUnexpected(e, { hub: true }),
  })
  const error = save.error ? expectedMessage(save.error, { hub: true }) : null

  if (plan.kind === 'blocked') {
    return (
      <Sheet open onClose={onClose} title={`No se puede desactivar ${m.name}`}>
        <p>{`Lo usan estos módulos activos: ${plan.dependents.join(', ')}. Desactívalos antes.`}</p>
        <Button onClick={onClose}>Entendido</Button>
      </Sheet>
    )
  }

  return (
    <Sheet open onClose={onClose} title={`${enable ? 'Activar' : 'Desactivar'} ${m.name}`}>
      {plan.kind === 'enable' ? (
        <>
          <p>Aparecerá en el panel y en la barra de abajo para toda la casa.</p>
          {plan.alsoEnables.length > 0 && (
            <p className="rounded-xl bg-amber-50 p-3 text-amber-900">{`Para usar ${m.name} también se activará: ${plan.alsoEnables.join(', ')}.`}</p>
          )}
        </>
      ) : (
        <p>Desaparecerá del panel y de la barra de abajo. Sus datos no se borran: volverán si lo activas de nuevo.</p>
      )}
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex flex-wrap gap-2">
        <Button variant={enable ? 'primary' : 'danger'} onClick={() => save.mutate()} disabled={save.isPending} className="flex-1">
          {save.isPending ? 'Guardando…' : enable ? 'Sí, activar' : 'Sí, desactivar'}
        </Button>
        <Button variant="secondary" onClick={onClose} disabled={save.isPending}>Cancelar</Button>
      </div>
    </Sheet>
  )
}
