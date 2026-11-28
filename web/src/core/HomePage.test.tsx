import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { HomePage } from './HomePage'

describe('HomePage', () => {
  it('muestra el saludo', () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <HomePage />
      </QueryClientProvider>,
    )
    expect(screen.getByRole('heading', { name: 'Hola casa' })).toBeInTheDocument()
  })
})
