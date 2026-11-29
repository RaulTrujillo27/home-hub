import { Button } from '../../ui/Button'
import { IosSteps } from './IosSteps'
import { useInstall } from './install'

/** "Instalar la app" in the household settings: always reachable, even after dismissing the panel notice. */
export function InstallGuide() {
  const { state, install } = useInstall()
  return (
    <section aria-labelledby="install-guide-title" className="flex flex-col gap-3 rounded-2xl border border-slate-200 bg-white p-4">
      <h2 id="install-guide-title" className="text-lg font-semibold">Instalar la app</h2>
      {state === 'installed' && <p className="text-slate-700">Ya estás usando la app instalada.</p>}
      {state === 'prompt' && (
        <>
          <p className="text-slate-700">Instálala en este dispositivo para abrirla como una app, también sin conexión.</p>
          <Button onClick={() => void install()}>Instalar</Button>
        </>
      )}
      {state === 'ios' && (
        <>
          <p className="text-slate-700">En iPhone y iPad se instala desde Safari:</p>
          <IosSteps />
        </>
      )}
      {state === 'manual' && (
        <p className="text-slate-700">
          Abre el menú del navegador y elige «Instalar aplicación» o «Añadir a la pantalla de inicio». En iPhone, ábrela en Safari.
        </p>
      )}
    </section>
  )
}
