import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { HttpResponse, http } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'
import type { MonitorSample, MonitorSnapshot } from '../../api/monitor'
import MonitorPage from './index'

function sample(goroutines: number): MonitorSample {
  return {
    time: new Date().toISOString(),
    cpuPercent: 1.5,
    cores: 4,
    goroutines,
    peakGoroutines: goroutines,
    states: { running: 1, blocked: 0, waiting: 1, syscall: 0, other: 0 },
    heapAlloc: 1024,
    heapSys: 2048,
    sys: 4096,
    gcCount: 2,
    gcPauseTotalMs: 1,
  }
}

function snapshot(workerAvailable: boolean): MonitorSnapshot {
  return {
    intervalSeconds: 10,
    retentionSeconds: 900,
    startedAt: new Date().toISOString(),
    uptimeSeconds: 100,
    goVersion: 'go1.26',
    current: sample(10),
    samples: [sample(10)],
    worker: {
      available: workerAvailable,
      error: workerAvailable ? undefined : 'etl-worker 不可用',
      intervalSeconds: 10,
      retentionSeconds: 900,
      startedAt: new Date().toISOString(),
      uptimeSeconds: 50,
      goVersion: 'go1.26',
      current: workerAvailable ? sample(5) : undefined,
      samples: workerAvailable ? [sample(5)] : [],
    },
  }
}

const server = setupServer(
  http.get(/\/api\/v1\/monitor$/, () => HttpResponse.json(snapshot(true))),
)

beforeAll(() => server.listen())
afterEach(() => server.resetHandlers())
afterAll(() => server.close())

function renderPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <MonitorPage />
    </QueryClientProvider>,
  )
}

describe('MonitorPage', () => {
  it('shows both etl-server and etl-worker metrics', async () => {
    renderPage()
    expect(await screen.findByText('etl-server')).toBeTruthy()
    expect(screen.getByText('etl-worker')).toBeTruthy()
    expect(screen.getAllByText(/go1.26/).length).toBeGreaterThanOrEqual(2)
  })

  it('shows a degraded notice when the worker is unavailable', async () => {
    server.use(http.get(/\/api\/v1\/monitor$/, () => HttpResponse.json(snapshot(false))))
    renderPage()
    expect(await screen.findByText(/etl-worker 指标不可用/)).toBeTruthy()
  })
})
