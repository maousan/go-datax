import {
  IconApps,
  IconDashboard,
  IconHistory,
  IconSettings,
  IconStorage,
  IconSwap,
} from '@arco-design/web-react/icon'
import type { ComponentType } from 'react'

export interface MenuRoute {
  key: string
  name: string
  icon?: ComponentType<{ className?: string }>
  path?: string
  children?: MenuRoute[]
}

export const menuRoutes: MenuRoute[] = [
  {
    key: 'overview',
    name: '概览',
    icon: IconDashboard,
    path: '/',
  },
  {
    key: 'data-sources',
    name: '数据源',
    icon: IconStorage,
    path: '/data-sources',
  },
  {
    key: 'datax',
    name: 'DataX',
    icon: IconSwap,
    children: [
      { key: 'sync-jobs', name: 'datax任务', path: '/sync-jobs' },
      { key: 'datasets', name: '数据集', path: '/datasets' },
      { key: 'collect-tasks', name: '采集任务', path: '/collect-tasks' },
      { key: 'run-history', name: '运行历史', path: '/runs' },
    ],
  },
  {
    key: 'etl',
    name: 'ETL',
    icon: IconApps,
    children: [
      { key: 'pipelines', name: 'Pipelines', path: '/pipelines' },
      { key: 'sources', name: '源与目标', path: '/sources' },
      { key: 'schedules', name: '调度', path: '/schedules' },
      { key: 'pipeline-runs', name: '运行记录', path: '/pipeline-runs' },
    ],
  },
  {
    key: 'operations',
    name: '运维',
    icon: IconHistory,
    children: [
      { key: 'service-monitor', name: '服务监控', path: '/monitor' },
      { key: 'alert-config', name: '告警配置', path: '/alerts/config' },
      { key: 'alert-logs', name: '告警日志', path: '/alerts/logs' },
    ],
  },
  {
    key: 'settings',
    name: '系统设置',
    icon: IconSettings,
    path: '/settings',
  },
]

export function flattenMenuRoutes(routes: MenuRoute[] = menuRoutes): MenuRoute[] {
  const result: MenuRoute[] = []
  const travel = (items: MenuRoute[]) => {
    items.forEach((item) => {
      if (item.path) result.push(item)
      if (item.children) travel(item.children)
    })
  }
  travel(routes)
  return result
}

function pathMatches(pathname: string, path?: string): boolean {
  if (!path) return false
  if (path === '/') return pathname === '/'
  return pathname === path || pathname.startsWith(`${path}/`)
}

function groupTrail(
  pathname: string,
  routes: MenuRoute[] = menuRoutes,
  trail: MenuRoute[] = [],
): MenuRoute[] {
  for (const route of routes) {
    if (!route.children?.length) continue
    if (route.children.some((child) => pathMatches(pathname, child.path))) {
      return [...trail, route]
    }
    const nested = groupTrail(pathname, route.children, [...trail, route])
    if (nested.length) return nested
  }
  return []
}

function matchingLeaf(pathname: string): MenuRoute | undefined {
  return flattenMenuRoutes()
    .filter((route) => pathMatches(pathname, route.path))
    .sort((a, b) => (b.path?.length ?? 0) - (a.path?.length ?? 0))[0]
}

export function selectedMenuKey(pathname: string): string {
  return matchingLeaf(pathname)?.path ?? '/'
}

export function openMenuKeys(pathname: string): string[] {
  return groupTrail(pathname).map((route) => route.key)
}

const DETAIL_LABELS: Record<string, string | ((pathname: string) => string)> = {
  '/data-sources': '数据源详情',
  '/datasets': (pathname) => (pathname.endsWith('/edit') ? '编辑数据集' : '新建数据集'),
  '/sync-jobs': '任务详情',
  '/pipelines': 'Pipeline 详情',
  '/pipeline-runs': '运行详情',
  '/runs': '运行详情',
}

export function breadcrumbFor(pathname: string): string[] {
  const leaf = matchingLeaf(pathname)
  if (!leaf) return ['概览']
  const labels = groupTrail(pathname).map((group) => group.name)
  labels.push(leaf.name)
  if (pathname !== leaf.path) {
    const detail = DETAIL_LABELS[leaf.path ?? '']
    if (typeof detail === 'function') labels.push(detail(pathname))
    else if (detail) labels.push(detail)
  }
  return labels
}
