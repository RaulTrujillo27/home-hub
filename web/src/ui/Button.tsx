import type { ButtonHTMLAttributes } from 'react'

export type ButtonVariant = 'primary' | 'secondary' | 'danger' | 'ghost'

const looks: Record<ButtonVariant, string> = {
  primary: 'bg-brand-600 text-white active:bg-brand-700',
  secondary: 'border border-slate-300 bg-white text-slate-800 active:bg-slate-100',
  danger: 'bg-red-700 text-white active:bg-red-800',
  ghost: 'bg-transparent text-brand-700 active:bg-slate-100',
}

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & { variant?: ButtonVariant }

/** Shared button: at least 44 px tall, visible focus ring, never submits by accident. */
export function Button({ variant = 'primary', className = '', type = 'button', ...props }: ButtonProps) {
  return (
    <button
      type={type}
      className={`min-h-11 rounded-xl px-5 font-semibold outline-none focus-visible:ring-2 focus-visible:ring-brand-600 focus-visible:ring-offset-2 disabled:opacity-60 ${looks[variant]} ${className}`}
      {...props}
    />
  )
}
