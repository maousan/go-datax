import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { HttpResponse, http } from 'msw'
import { setupServer } from 'msw/node'
import { MemoryRouter } from 'react-router'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest'
import type {
  Overview,
  OverviewFailedTarget,
  OverviewRecentActivity,
  OverviewScope,
} from '../../api/runs'
import AuthProvider from '../../auth/AuthProvider'
import { clearToken, setToken } from '../../auth/storage'
import OverviewPage from './index'

const activities: Record<'datax' | 'pipeline', OverviewRecentActivity> = {
  datax: {
    sourceKind: 'datax',
    id: 42,
    name: 'nightly-sync',
    entityId: 7,
    status: 'succeeded',
    trigger: 'manual',
    startedAt: '2026-11-30T01:00:00Z',
    finishedAt: '2026-11-30T01:05:00Z',
    readRecords: 100,
    writeRecords: 0,
    versionNumber: 0,
  },
  pipeline: {
    sourceKind: 'pipeline',
    id: 44,
    name: 'orders-etl',
    entityId: 11,
    status: 'failed',
    trigger: 'schedule',
    startedAt: '2026-11-30T02:00:00Z',
    finishedAt: '2026-11-30T02:10:00Z',
    readRecords: 40,
    writeRecords: 40,
    versionNumber: 3,
  },
}

const failedTargets: Record<'datax' | 'pipeline', OverviewFailedTarget> = {
  datax: { sourceKind: 'datax', entityId: 7, name: 'nightly-sync', failures: 1 },
  pipeline: { sourceKind: 'pipeline', entityId: 11, name: 'orders-etl', failures: 2 },
}

function overviewFixture(scope: OverviewScope): Overview {
  const includeDataX = scope !== 'etl'
  const includePipeline = scope !== 'datax'
  return {
    dataSourceCount: 1,
    syncJobCount: 1,
    pipelineCount: 1,
    scope,
    windowHours: 24,
    totalRuns: (includeDataX ? 1 : 0) + (includePipeline ? 1 : 0),
    successRate: includeDataX ? 0.5 : 0,
    statusCounts: {
      queued: 0,
      running: 0,
      succeeded: includeDataX ? 1 : 0,
      failed: includePipeline ? 1 : 0,
      canceled: 0,
    },
    runningRuns: 0,
    failedRuns: includePipeline ? 1 : 0,
    readRecords: (includeDataX ? 100 : 0) + (includePipeline ? 40 : 0),
    readBytes: 1400,
    dailyStats: [],
    failedJobs: includeDataX ? [{ jobId: 7, jobName: 'nightly-sync', failures: 1 }] : [],
    failedTargets: [
      ...(includeDataX ? [failedTargets.datax] : []),
      ...(includePipeline ? [failedTargets.pipeline] : []),
    ],
    recentRuns: [],
    recentActivities: [
      ...(includeDataX ? [activities.datax] : []),
      ...(includePipeline ? [activities.pipeline] : []),
    ],
  }
}

const requestedScopes: string[] = []

const server = setupServer(
  http.get(/\/api\/v1\/health$/, () =>
    HttpResponse.json({ status: 'ok', version: 'test', dataxVersion: 'test' }),
  ),
  http.get(/\/api\/v1\/auth\/me$/, () =>
    HttpResponse.json({ username: 'admin', expiresAt: '2099-01-01T00:00:00Z' }),
  ),
  http.get(/\/api\/v1\/overview$/, ({ request }) => {
    const scope = (new URL(request.url).searchParams.get('scope') ?? 'all') as OverviewScope
    requestedScopes.push(scope)
    return HttpResponse.json(overviewFixture(scope))
  }),
)

beforeAll(() => server.listen())
beforeEach(() => {
  requestedScopes.length = 0
  setToken('test-token')
})
afterEach(() => {
  server.resetHandlers()
  clearToken()
})
afterAll(() => server.close())

function renderPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <AuthProvider>
        <MemoryRouter>
          <OverviewPage />
        </MemoryRouter>
      </AuthProvider>
    </QueryClientProvider>,
  )
}

describe('OverviewPage', () => {
  it('merges DataX and ETL runs into one overview', async () => {
    renderPage()

    expect((await screen.findAllByText('nightly-sync')).length).toBeGreaterThan(0)
    expect(screen.getAllByText('orders-etl').length).toBeGreaterThan(0)
    expect(screen.getAllByText('DataX').length).toBeGreaterThan(0)
    expect(screen.getAllByText('ETL').length).toBeGreaterThan(0)
    expect(screen.getAllByText('Pipelines').length).toBeGreaterThan(0)
    expect(screen.getByText('v3')).toBeTruthy()
    expect(screen.getByText('100 / -')).toBeTruthy()
    expect(screen.getByText('40 / 40')).toBeTruthy()
  })

  it('refetches the overview when the scope changes', async () => {
    renderPage()
    await screen.findAllByText('nightly-sync')

    fireEvent.click(screen.getByRole('radio', { name: 'ETL' }))

    await waitFor(() => expect(requestedScopes).toContain('etl'))
    await waitFor(() => expect(screen.queryAllByText('nightly-sync')).toHaveLength(0))
    expect(screen.getAllByText('orders-etl').length).toBeGreaterThan(0)

    fireEvent.click(screen.getByRole('radio', { name: 'DataX' }))

    await waitFor(() => expect(requestedScopes).toContain('datax'))
    await waitFor(() => expect(screen.queryAllByText('orders-etl')).toHaveLength(0))
    expect(screen.getAllByText('nightly-sync').length).toBeGreaterThan(0)
  })
})
