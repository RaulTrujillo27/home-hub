import { useId, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode, type SelectHTMLAttributes } from 'react'

type FieldProps = InputHTMLAttributes<HTMLInputElement> & {
  label: string
  hint?: ReactNode
  /** Inline error, announced and linked to the input via aria-describedby. */
  error?: string | null
}

export function Field({ label, hint, error, id, className = '', ...input }: FieldProps) {
  const auto = useId()
  const inputId = id ?? auto
  const hintId = hint ? `${inputId}-hint` : undefined
  const errorId = error ? `${inputId}-error` : undefined
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={inputId} className="font-medium text-slate-800">
        {label}
      </label>
      <input
        id={inputId}
        aria-invalid={error ? true : undefined}
        aria-describedby={[hintId, errorId].filter(Boolean).join(' ') || undefined}
        className={`min-h-11 rounded-xl border bg-white px-3 text-base outline-none focus-visible:ring-2 focus-visible:ring-brand-600 ${
          error ? 'border-red-600' : 'border-slate-300'
        } ${className}`}
        {...input}
      />
      {hint && (
        <p id={hintId} className="text-sm text-slate-600">
          {hint}
        </p>
      )}
      {error && (
        <p id={errorId} role="alert" className="text-sm font-medium text-red-700">
          {error}
        </p>
      )}
    </div>
  )
}

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & { variant?: 'primary' | 'secondary' }

export function Button({ variant = 'primary', className = '', type = 'button', ...props }: ButtonProps) {
  const look =
    variant === 'primary'
      ? 'bg-brand-600 text-white active:bg-brand-700 disabled:opacity-60'
      : 'border border-slate-300 bg-white text-slate-800 active:bg-slate-100 disabled:opacity-60'
  return (
    <button
      type={type}
      className={`min-h-11 rounded-xl px-5 font-semibold outline-none focus-visible:ring-2 focus-visible:ring-brand-600 focus-visible:ring-offset-2 ${look} ${className}`}
      {...props}
    />
  )
}

/** Mobile-first frame for the public auth pages. */
export function AuthLayout({ title, children }: { title: string; children: ReactNode }) {
  return (
    <main className="mx-auto flex min-h-dvh max-w-md flex-col justify-center gap-6 px-4 py-8">
      <div className="flex flex-col gap-1">
        <p className="text-sm font-semibold uppercase tracking-wide text-brand-600">Hub Familiar</p>
        <h1 className="text-3xl font-bold tracking-tight">{title}</h1>
      </div>
      {children}
    </main>
  )
}

type SelectProps = SelectHTMLAttributes<HTMLSelectElement> & { label: string }

export function Select({ label, id, className = '', children, ...select }: SelectProps) {
  const auto = useId()
  const selectId = id ?? auto
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={selectId} className="font-medium text-slate-800">{label}</label>
      <select
        id={selectId}
        className={`min-h-11 rounded-xl border border-slate-300 bg-white px-3 text-base outline-none focus-visible:ring-2 focus-visible:ring-brand-600 ${className}`}
        {...select}
      >
        {children}
      </select>
    </div>
  )
}
