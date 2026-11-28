import { useState } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { Avatar } from './Avatar'
import { Button } from './Button'
import { initials, readableTextColor } from './color'
import { EmptyState } from './EmptyState'
import { ErrorState } from './ErrorState'
import { ListItem } from './ListItem'
import { Sheet } from './Sheet'
import { Skeleton } from './Skeleton'

describe('Button', () => {
  it('es type="button" por defecto, alto táctil y foco visible', () => {
    render(<Button>Guardar</Button>)
    const button = screen.getByRole('button', { name: 'Guardar' })
    expect(button).toHaveAttribute('type', 'button')
    expect(button.className).toContain('min-h-11')
    expect(button.className).toContain('focus-visible:ring-2')
  })

  it('respeta type, variante y disabled', () => {
    const onClick = vi.fn()
    render(
      <Button type="submit" variant="danger" disabled onClick={onClick}>
        Borrar
      </Button>,
    )
    const button = screen.getByRole('button', { name: 'Borrar' })
    expect(button).toHaveAttribute('type', 'submit')
    expect(button.className).toContain('bg-red-700')
    fireEvent.click(button)
    expect(onClick).not.toHaveBeenCalled()
  })
})

describe('Sheet', () => {
  function Harness() {
    const [open, setOpen] = useState(false)
    return (
      <>
        <button type="button" onClick={() => setOpen(true)}>Abrir</button>
        <Sheet open={open} onClose={() => setOpen(false)} title="Nueva nota">
          <button type="button">Primero</button>
          <button type="button">Último</button>
        </Sheet>
      </>
    )
  }

  it('es un diálogo modal con título, mueve el foco dentro y lo devuelve al cerrar con Escape', () => {
    render(<Harness />)
    const opener = screen.getByRole('button', { name: 'Abrir' })
    opener.focus()
    fireEvent.click(opener)
    const dialog = screen.getByRole('dialog', { name: 'Nueva nota' })
    expect(dialog).toHaveAttribute('aria-modal', 'true')
    expect(dialog).toContainElement(document.activeElement as HTMLElement)
    fireEvent.keyDown(dialog, { key: 'Escape' })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(opener).toHaveFocus()
  })

  it('el botón Cerrar cierra y el foco no se escapa con Tab', () => {
    render(<Harness />)
    fireEvent.click(screen.getByRole('button', { name: 'Abrir' }))
    const dialog = screen.getByRole('dialog')
    const last = screen.getByRole('button', { name: 'Último' })
    last.focus()
    fireEvent.keyDown(dialog, { key: 'Tab' })
    expect(screen.getByRole('button', { name: 'Cerrar' })).toHaveFocus()
    fireEvent.keyDown(dialog, { key: 'Tab', shiftKey: true })
    expect(last).toHaveFocus()
    fireEvent.click(screen.getByRole('button', { name: 'Cerrar' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
})

describe('ListItem', () => {
  it('pinta título, descripción y acciones dentro de un elemento de lista', () => {
    render(
      <ul>
        <ListItem leading={<span>📌</span>} title="Tablón" description="Notas para la casa" trailing={<Button>Activar</Button>} />
      </ul>,
    )
    const item = screen.getByRole('listitem')
    expect(item).toHaveTextContent('Tablón')
    expect(item).toHaveTextContent('Notas para la casa')
    expect(item.querySelector('button')).toHaveTextContent('Activar')
  })
})

describe('EmptyState', () => {
  it('tiene un encabezado, texto y acción opcional', () => {
    render(<EmptyState icon="📭" title="Aún no hay notas" action={<Button>Escribir una nota</Button>}>Publica la primera.</EmptyState>)
    expect(screen.getByRole('heading', { name: 'Aún no hay notas' })).toBeInTheDocument()
    expect(screen.getByText('Publica la primera.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Escribir una nota' })).toBeInTheDocument()
  })
})

describe('ErrorState', () => {
  it('se anuncia como alerta, con mensaje por defecto y Reintentar', () => {
    const onRetry = vi.fn()
    render(<ErrorState message={null} onRetry={onRetry} />)
    expect(screen.getByRole('alert')).toHaveTextContent('No se ha podido cargar la información.')
    fireEvent.click(screen.getByRole('button', { name: 'Reintentar' }))
    expect(onRetry).toHaveBeenCalled()
  })

  it('sin onRetry no muestra el botón', () => {
    render(<ErrorState message="Sin conexión" />)
    expect(screen.getByRole('alert')).toHaveTextContent('Sin conexión')
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})

describe('Skeleton', () => {
  it('es un estado con su texto para lectores de pantalla', () => {
    render(<Skeleton label="Cargando notas…" />)
    expect(screen.getByRole('status')).toHaveTextContent('Cargando notas…')
  })
})

describe('Avatar', () => {
  it('muestra las iniciales sobre el color de la membership con texto legible', () => {
    render(<Avatar name="Ana María" color="#1E3A8A" />)
    const avatar = screen.getByText('AM')
    expect(avatar).toHaveAttribute('aria-hidden', 'true')
    expect(avatar).toHaveStyle({ backgroundColor: '#1E3A8A', color: '#FFFFFF' })
  })

  it('con label se anuncia como imagen', () => {
    render(<Avatar name="Luis" color="#FDE68A" label />)
    expect(screen.getByRole('img', { name: 'Luis' })).toHaveTextContent('L')
  })

  it('elige el color de texto con más contraste y cae a neutro sin color', () => {
    expect(readableTextColor('#FDE68A')).toBe('#0F172A')
    expect(readableTextColor('#2563EB')).toBe('#FFFFFF')
    expect(readableTextColor('')).toBe('#0F172A')
    expect(readableTextColor('no-es-color')).toBe('#0F172A')
    expect(initials('  luis   pérez gómez ')).toBe('LP')
    expect(initials('')).toBe('?')
  })
})
