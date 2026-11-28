import { render, screen } from '@testing-library/react'
import { HomePage } from './HomePage'

describe('HomePage', () => {
  it('muestra el saludo', () => {
    render(<HomePage />)
    expect(screen.getByRole('heading', { name: 'Hola casa' })).toBeInTheDocument()
  })
})
