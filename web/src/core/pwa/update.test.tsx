import { fireEvent, render, screen } from '@testing-library/react'
import { UpdateNotice } from './UpdateNotice'

const sw = vi.hoisted(() => ({ needRefresh: false, update: vi.fn(async () => {}) }))

vi.mock('virtual:pwa-register/react', () => ({
  useRegisterSW: () => ({
    needRefresh: [sw.needRefresh, () => {}],
    offlineReady: [false, () => {}],
    updateServiceWorker: sw.update,
  }),
}))

afterEach(() => {
  sw.needRefresh = false
  sw.update.mockClear()
})

describe('aviso de versión nueva', () => {
  it('sin versión nueva no muestra nada', () => {
    render(<UpdateNotice />)
    expect(screen.queryByText('Hay una versión nueva')).not.toBeInTheDocument()
  })

  it('con versión nueva avisa y solo actualiza cuando la persona pulsa «Actualizar»', () => {
    sw.needRefresh = true
    render(<UpdateNotice />)
    expect(screen.getByRole('status')).toHaveTextContent('Hay una versión nueva')
    expect(sw.update).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Actualizar' }))
    expect(sw.update).toHaveBeenCalledWith(true)
  })
})
