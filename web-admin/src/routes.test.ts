import { describe, expect, it } from 'vitest'
import {
  breadcrumbFor,
  flattenMenuRoutes,
  menuRoutes,
  openMenuKeys,
  selectedMenuKey,
} from './routes'

function childNames(key: string): string[] {
  const group = menuRoutes.find((route) => route.key === key)
  return group?.children?.map((child) => child.name) ?? []
}

describe('menu routes', () => {
  it('matches the ADR-0009 top-level navigation', () => {
    expect(menuRoutes.map((route) => route.name)).toEqual([
      '概览',
      '数据源',
      'DataX',
      'ETL',
      '运维',
      '系统设置',
    ])
    expect(childNames('datax')).toEqual(['datax任务', '数据集', '采集任务', '运行历史'])
    expect(childNames('etl')).toEqual(['Pipelines', '源与目标', '调度', '运行记录'])
    expect(childNames('operations')).toEqual(['服务监控', '告警配置', '告警日志'])
  })

  it('keeps every legacy page route in the menu tree', () => {
    const paths = flattenMenuRoutes().map((route) => route.path).filter(Boolean)
    for (const legacy of [
      '/', '/data-sources', '/datasets', '/sync-jobs', '/collect-tasks', '/runs',
      '/sources', '/pipelines', '/schedules', '/pipeline-runs', '/monitor',
      '/alerts/config', '/alerts/logs', '/settings',
    ]) {
      expect(paths).toContain(legacy)
    }
  })

  it('keeps DataX items in one menu and data sources top-level', () => {
    expect(flattenMenuRoutes().find((route) => route.path === '/sync-jobs')?.name).toBe('datax任务')
    expect(flattenMenuRoutes().find((route) => route.path === '/runs')?.name).toBe('运行历史')
    expect(selectedMenuKey('/runs/42')).toBe('/runs')
    expect(openMenuKeys('/runs/42')).toEqual(['datax'])
    expect(openMenuKeys('/sync-jobs/3')).toEqual(['datax'])
    expect(openMenuKeys('/datasets/new')).toEqual(['datax'])
    expect(openMenuKeys('/data-sources/3')).toEqual([])
  })

  it('opens ETL and operations groups for their child routes', () => {
    expect(openMenuKeys('/pipelines/1')).toEqual(['etl'])
    expect(openMenuKeys('/pipeline-runs/1')).toEqual(['etl'])
    expect(openMenuKeys('/schedules')).toEqual(['etl'])
    expect(openMenuKeys('/monitor')).toEqual(['operations'])
    expect(openMenuKeys('/alerts/config')).toEqual(['operations'])
    expect(selectedMenuKey('/sources')).toBe('/sources')
    expect(selectedMenuKey('/')).toBe('/')
    expect(openMenuKeys('/collect-tasks')).toEqual(['datax'])
  })

  it('keeps breadcrumbs aligned with the new IA', () => {
    expect(breadcrumbFor('/')).toEqual(['概览'])
    expect(breadcrumbFor('/data-sources')).toEqual(['数据源'])
    expect(breadcrumbFor('/data-sources/7')).toEqual(['数据源', '数据源详情'])
    expect(breadcrumbFor('/sync-jobs/7')).toEqual(['DataX', 'datax任务', '任务详情'])
    expect(breadcrumbFor('/runs/7')).toEqual(['DataX', '运行历史', '运行详情'])
    expect(breadcrumbFor('/alerts/logs')).toEqual(['运维', '告警日志'])
    expect(breadcrumbFor('/pipelines/7')).toEqual(['ETL', 'Pipelines', 'Pipeline 详情'])
    expect(breadcrumbFor('/settings')).toEqual(['系统设置'])
    expect(breadcrumbFor('/nope')).toEqual(['概览'])
  })
})
