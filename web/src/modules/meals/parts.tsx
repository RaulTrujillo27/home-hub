import { useId, type TextareaHTMLAttributes } from 'react'

export type Notice = { text: string; error?: boolean }

/** What just happened (aria-live) or the expected error, with a close button. */
export function NoticeBar({ notice, onDismiss }: { notice: Notice | null; onDismiss: () => void }) {
  const close = (
    <button
      type="button"
      onClick={onDismiss}
      aria-label="Cerrar aviso"
      className="flex size-11 shrink-0 items-center justify-center rounded-full outline-none focus-visible:ring-2 focus-visible:ring-brand-600"
    >
      <span aria-hidden="true">✕</span>
    </button>
  )
  return (
    <>
      <div role="status" aria-live="polite">
        {notice && !notice.error && (
          <div className="flex items-center gap-2 rounded-2xl bg-slate-900 p-2 pl-4 text-white">
            <p className="min-w-0 flex-1">{notice.text}</p>
            {close}
          </div>
        )}
      </div>
      {notice?.error && (
        <div role="alert" className="flex items-center gap-2 rounded-2xl border border-red-200 bg-red-50 p-2 pl-4 text-red-800">
          <p className="min-w-0 flex-1">{notice.text}</p>
          {close}
        </div>
      )}
    </>
  )
}

type TextAreaProps = TextareaHTMLAttributes<HTMLTextAreaElement> & { label: string; hint?: string; error?: string | null }

/** Multi-line field with its label, hint and inline error (same look as Field). */
export function TextArea({ label, hint, error, id, className = '', ...area }: TextAreaProps) {
  const auto = useId()
  const areaId = id ?? auto
  const hintId = hint ? `${areaId}-hint` : undefined
  const errorId = error ? `${areaId}-error` : undefined
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={areaId} className="font-medium text-slate-800">{label}</label>
      <textarea
        id={areaId}
        aria-invalid={error ? true : undefined}
        aria-describedby={[hintId, errorId].filter(Boolean).join(' ') || undefined}
        className={`min-h-24 rounded-xl border bg-white px-3 py-2 text-base outline-none focus-visible:ring-2 focus-visible:ring-brand-600 ${
          error ? 'border-red-600' : 'border-slate-300'
        } ${className}`}
        {...area}
      />
      {hint && <p id={hintId} className="text-sm text-slate-600">{hint}</p>}
      {error && <p id={errorId} role="alert" className="text-sm font-medium text-red-700">{error}</p>}
    </div>
  )
}

export const chipCls =
  'flex min-h-11 items-center rounded-full border border-slate-300 bg-white px-3 font-medium text-slate-800 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 aria-pressed:border-brand-600 aria-pressed:bg-teal-50 aria-pressed:text-brand-700'
