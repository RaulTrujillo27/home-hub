import { useState } from 'react'
import { Button } from '../../ui/Button'
import { IosSteps } from './IosSteps'
import { useInstallNotice } from './install'

/** Panel notice inviting to install the app (iPhone steps or Android "Instalar"); dismissible for good. */
export function InstallNotice() {
  const { state, install, visible, dismiss } = useInstallNotice()
  const [installedNow, setInstalledNow] = useState(false)

  if (installedNow && state === 'installed') {
    return (
      <p role="status" className="rounded-2xl border border-brand-600/30 bg-brand-600/10 p-4 text-brand-700">
        Hub Familiar se ha instalado. Ya puedes abrirla desde la pantalla de inicio.
      </p>
    )
  }
  if (!visible) return null

  return (
    <section aria-labelledby="install-notice-title" className="flex flex-col gap-3 rounded-2xl border border-brand-600/30 bg-white p-4">
      <h2 id="install-notice-title" className="text-lg font-semibold">Instala Hub Familiar</h2>
      {state === 'ios' ? (
        <>
          <p className="text-slate-700">Añádela a tu pantalla de inicio para abrirla como una app:</p>
          <IosSteps />
        </>
      ) : (
        <p className="text-slate-700">Ábrela como una app desde la pantalla de inicio, también sin conexión.</p>
      )}
      <div className="flex flex-wrap gap-2">
        {state === 'prompt' && (
          <Button
            className="flex-1"
            onClick={() => {
              setInstalledNow(true)
              void install()
            }}
          >
            Instalar
          </Button>
        )}
        <Button variant="ghost" onClick={dismiss}>Ahora no</Button>
      </div>
    </section>
  )
}
