import {
  Card,
  Empty,
  Grid,
  Link,
  Radio,
  Skeleton,
  Space,
  Table,
  Tag,
  Typography,
} from '@arco-design/web-react'
import type { TableColumnProps } from '@arco-design/web-react'
import {
  IconCheckCircle,
  IconClockCircle,
  IconCloseCircle,
  IconDashboard,
  IconFile,
  IconHistory,
  IconLoading,
  IconMinusCircle,
  IconPlayArrow,
  IconPlus,
  IconStorage,
  IconSync,
  IconUpload,
} from '@arco-design/web-react/icon'
import { useMemo, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router'
import {
  Area,
  AreaChart,
  Bar,
  BarChart,
  CartesianGrid,
  Cell,
  Legend,
  Pie,
  PieChart,
  ResponsiveContainer,
  Tooltip as ChartTooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { useMe } from '../../api/auth'
import { useHealth } from '../../api/health'
import {
  useOverview,
  type OverviewRecentActivity,
  type OverviewScope,
  type OverviewSourceKind,
  type Run,
} from '../../api/runs'
import { useAuth } from '../../auth/AuthContext'
import RunStatusTag from '../../components/RunStatusTag'
import { formatBytes, formatCount, formatTime, formatTimeShort } from '../../utils/format'
import styles from './style/index.module.less'

const { Row, Col } = Grid

const STATUS_META: Record<Run['status'], { label: string; color: string }> = {
  queued: { label: '排队中', color: '#FF7D00' },
  succeeded: { label: '成功', color: '#00B42A' },
  failed: { label: '失败', color: '#F53F3F' },
  running: { label: '运行中', color: '#165DFF' },
  canceled: { label: '已取消', color: '#86909C' },
}

const RUN_STATUS_ITEMS: { status: Run['status']; label: string; icon: ReactNode }[] = [
  { status: 'succeeded', label: '成功', icon: <IconCheckCircle /> },
  { status: 'failed', label: '失败', icon: <IconCloseCircle /> },
  { status: 'canceled', label: '已取消', icon: <IconMinusCircle /> },
  { status: 'running', label: '运行中', icon: <IconLoading /> },
  { status: 'queued', label: '排队中', icon: <IconClockCircle /> },
]

interface StatisticItemProps {
  icon: ReactNode
  title: string
  count: ReactNode
  unit?: ReactNode
  loading?: boolean
}

function StatisticItem({ icon, title, count, unit, loading }: StatisticItemProps) {
  return (
    <div className={styles.item}>
      <div className={styles.icon}>{icon}</div>
      <div>
        <Skeleton loading={loading} text={{ rows: 2, width: 60 }} animation>
          <div className={styles.title}>{title}</div>
          <div className={styles.count}>
            {count}
            {unit ? <span className={styles.unit}>{unit}</span> : null}
          </div>
        </Skeleton>
      </div>
    </div>
  )
}

const SOURCE_META: Record<OverviewSourceKind, { label: string; color: string }> = {
  datax: { label: 'DataX', color: 'gray' },
  pipeline: { label: 'ETL', color: 'arcoblue' },
}

const SCOPE_OPTIONS: { label: string; value: OverviewScope }[] = [
  { label: '全部', value: 'all' },
  { label: 'DataX', value: 'datax' },
  { label: 'ETL', value: 'etl' },
]

const SHORTCUTS: Record<OverviewScope, { title: string; path: string; icon: ReactNode }[]> = {
  all: [
    { title: '新建数据源', path: '/data-sources?action=create', icon: <IconPlus /> },
    { title: '新建任务', path: '/sync-jobs?action=create', icon: <IconSync /> },
    { title: 'Pipelines', path: '/pipelines', icon: <IconPlayArrow /> },
    { title: 'DataX 历史', path: '/runs', icon: <IconHistory /> },
    { title: 'ETL 记录', path: '/pipeline-runs', icon: <IconHistory /> },
    { title: '服务监控', path: '/monitor', icon: <IconDashboard /> },
  ],
  datax: [
    { title: '新建任务', path: '/sync-jobs?action=create', icon: <IconSync /> },
    { title: '导入任务', path: '/sync-jobs?action=import', icon: <IconUpload /> },
    { title: '运行历史', path: '/runs', icon: <IconHistory /> },
    { title: 'datax任务', path: '/sync-jobs', icon: <IconSync /> },
    { title: '数据集', path: '/datasets', icon: <IconFile /> },
    { title: '采集任务', path: '/collect-tasks', icon: <IconHistory /> },
  ],
  etl: [
    { title: 'Pipelines', path: '/pipelines', icon: <IconPlayArrow /> },
    { title: '源与目标', path: '/sources', icon: <IconStorage /> },
    { title: '调度', path: '/schedules', icon: <IconHistory /> },
    { title: '运行记录', path: '/pipeline-runs', icon: <IconHistory /> },
    { title: '服务监控', path: '/monitor', icon: <IconDashboard /> },
    { title: '数据源管理', path: '/data-sources', icon: <IconStorage /> },
  ],
}

const DOC_LINKS = [
  { title: '快速开始', href: 'https://github.com/maousan/go-datax/blob/main/docs/QUICKSTART.md' },
  { title: '用户指南', href: 'https://github.com/maousan/go-datax/blob/main/docs/USER_GUIDE.md' },
  { title: '架构设计', href: 'https://github.com/maousan/go-datax/blob/main/docs/ARCHITECTURE.md' },
  { title: '问题反馈', href: 'https://github.com/maousan/go-datax/issues' },
]

const CHART_MODES = [
  { label: '运行次数', value: 'runs' },
  { label: '读取记录', value: 'records' },
]

const ICON_STYLE = { fontSize: 24 }

export default function OverviewPage() {
  const navigate = useNavigate()
  const [scope, setScope] = useState<OverviewScope>('all')
  const overview = useOverview(24, scope)
  const health = useHealth()
  const { token } = useAuth()
  const me = useMe(Boolean(token))
  const [chartMode, setChartMode] = useState<'runs' | 'records'>('runs')

  const data = overview.data
  const successRate = ((data?.successRate ?? 0) * 100).toFixed(1)
  const dailyStats = data?.dailyStats ?? []
  const failedTargets = data?.failedTargets ?? []
  const recentActivities = data?.recentActivities ?? []
  const shortcuts = SHORTCUTS[scope]

  const statItems = [
    {
      key: 'data-sources',
      title: '数据源',
      count: data?.dataSourceCount ?? 0,
      unit: '个',
      icon: <IconStorage style={{ ...ICON_STYLE, color: 'rgb(var(--primary-6))' }} />,
    },
    ...(scope === 'etl'
      ? []
      : [
          {
            key: 'datax-jobs',
            title: 'datax任务',
            count: data?.syncJobCount ?? 0,
            unit: '个',
            icon: <IconSync style={{ ...ICON_STYLE, color: 'rgb(var(--primary-6))' }} />,
          },
        ]),
    ...(scope === 'datax'
      ? []
      : [
          {
            key: 'pipelines',
            title: 'Pipelines',
            count: data?.pipelineCount ?? 0,
            unit: '个',
            icon: (
              <IconPlayArrow style={{ ...ICON_STYLE, color: STATUS_META.succeeded.color }} />
            ),
          },
        ]),
    {
      key: 'running',
      title: '当前运行中',
      count: data?.runningRuns ?? 0,
      unit: '个',
      icon: <IconPlayArrow style={{ ...ICON_STYLE, color: STATUS_META.running.color }} />,
    },
  ]

  const statusData = useMemo(() => {
    if (!data) return []
    return (Object.keys(STATUS_META) as Run['status'][])
      .map((status) => ({
        type: STATUS_META[status].label,
        value: data.statusCounts?.[status] ?? 0,
        color: STATUS_META[status].color,
      }))
      .filter((item) => item.value > 0)
  }, [data])

  const runTotal = statusData.reduce((sum, item) => sum + item.value, 0)

  const healthLabel = health.isError
    ? { color: 'red', text: '服务未连接' }
    : health.isSuccess
      ? { color: 'green', text: '服务正常' }
      : { color: 'gray', text: '服务连接中' }

  const recentActivityColumns: TableColumnProps<OverviewRecentActivity>[] = [
    {
      title: '编号',
      dataIndex: 'id',
      width: 64,
      render: (id: number, activity) => (
        <Link
          onClick={() =>
            navigate(activity.sourceKind === 'pipeline' ? `/pipeline-runs/${id}` : `/runs/${id}`)
          }
          style={{ whiteSpace: 'nowrap' }}
        >
          #{id}
        </Link>
      ),
    },
    {
      title: '来源',
      dataIndex: 'sourceKind',
      width: 68,
      render: (kind: OverviewSourceKind) => (
        <Tag color={SOURCE_META[kind].color}>{SOURCE_META[kind].label}</Tag>
      ),
    },
    {
      title: '名称',
      dataIndex: 'name',
      ellipsis: true,
      render: (name: string, activity) => (
        <Space size={4}>
          {activity.entityId ? (
            <Link
              onClick={() =>
                navigate(
                  activity.sourceKind === 'pipeline'
                    ? `/pipelines/${activity.entityId}`
                    : `/sync-jobs/${activity.entityId}`,
                )
              }
            >
              {name}
            </Link>
          ) : (
            name
          )}
          {activity.sourceKind === 'pipeline' && activity.versionNumber > 0 ? (
            <Tag>v{activity.versionNumber}</Tag>
          ) : null}
        </Space>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 84,
      render: (status: Run['status']) => <RunStatusTag status={status} />,
    },
    {
      title: '读取 / 写入',
      width: 112,
      render: (_, activity) =>
        activity.sourceKind === 'pipeline'
          ? `${formatCount(activity.readRecords)} / ${formatCount(activity.writeRecords)}`
          : `${formatCount(activity.readRecords)} / -`,
    },
    {
      title: '开始时间',
      dataIndex: 'startedAt',
      width: 112,
      render: (value: string) => (
        <span title={formatTime(value)} style={{ whiteSpace: 'nowrap' }}>
          {formatTimeShort(value)}
        </span>
      ),
    },
  ]

  return (
    <div className={styles.wrapper}>
      <div className={styles.left}>
        <Card>
          <div className={styles['welcome-header']}>
            <Typography.Title heading={5} style={{ margin: 0 }}>
              欢迎回来，{me.data?.username ?? 'admin'}
            </Typography.Title>
            <Radio.Group
              type="button"
              value={scope}
              onChange={(value) => setScope(value as OverviewScope)}
              options={SCOPE_OPTIONS}
            />
          </div>

          <Row gutter={16} style={{ marginTop: 20, marginBottom: 16 }}>
            {statItems.map((item) => (
              <Col key={item.key} span={24 / statItems.length}>
                <StatisticItem
                  icon={item.icon}
                  title={item.title}
                  count={item.count}
                  unit={item.unit}
                  loading={overview.isLoading}
                />
              </Col>
            ))}
          </Row>

          <Row gutter={16}>
            <Col span={8}>
              <StatisticItem
                icon={<IconHistory style={{ ...ICON_STYLE, color: 'rgb(var(--primary-6))' }} />}
                title={`近 ${data?.windowHours ?? 24} 小时运行`}
                count={data?.totalRuns ?? 0}
                unit="次"
                loading={overview.isLoading}
              />
            </Col>
            <Col span={8}>
              <StatisticItem
                icon={
                  <IconCheckCircle style={{ ...ICON_STYLE, color: STATUS_META.succeeded.color }} />
                }
                title="运行成功率"
                count={successRate}
                unit="%"
                loading={overview.isLoading}
              />
            </Col>
            <Col span={8}>
              <StatisticItem
                icon={<IconCloseCircle style={{ ...ICON_STYLE, color: STATUS_META.failed.color }} />}
                title="失败运行"
                count={data?.failedRuns ?? 0}
                unit="次"
                loading={overview.isLoading}
              />
            </Col>
          </Row>

          <div className={styles['section-header']} style={{ marginTop: 24 }}>
            <Typography.Paragraph className={styles['chart-title']} style={{ margin: 0 }}>
              运行趋势
              <span className={styles['chart-sub-title']}>（近 14 天）</span>
            </Typography.Paragraph>
            <Space size={12}>
              <Typography.Text type="secondary">
                近 {data?.windowHours ?? 24} 小时：{formatCount(data?.readRecords)} 条 ·{' '}
                {formatBytes(data?.readBytes)}
              </Typography.Text>
              <Radio.Group
                type="button"
                size="small"
                value={chartMode}
                onChange={setChartMode}
                options={CHART_MODES}
              />
            </Space>
          </div>

          <ResponsiveContainer width="100%" height={320}>
            {chartMode === 'runs' ? (
              <BarChart data={dailyStats} margin={{ top: 10, right: 10, left: 0, bottom: 0 }}>
                <CartesianGrid strokeDasharray="3 3" vertical={false} stroke="#E5E6EB" />
                <XAxis
                  dataKey="date"
                  tickLine={false}
                  axisLine={false}
                  tick={{ fill: '#86909C', fontSize: 12 }}
                  tickFormatter={(value: string) => value.slice(5)}
                />
                <YAxis
                  allowDecimals={false}
                  tickLine={false}
                  axisLine={false}
                  width={32}
                  tick={{ fill: '#86909C', fontSize: 12 }}
                />
                <ChartTooltip labelFormatter={(value) => `日期：${value}`} />
                <Legend />
                <Bar
                  dataKey="succeeded"
                  name="成功"
                  stackId="runs"
                  fill={STATUS_META.succeeded.color}
                />
                <Bar dataKey="failed" name="失败" stackId="runs" fill={STATUS_META.failed.color} />
                <Bar
                  dataKey="canceled"
                  name="已取消"
                  stackId="runs"
                  fill={STATUS_META.canceled.color}
                  radius={[4, 4, 0, 0]}
                />
              </BarChart>
            ) : (
              <AreaChart data={dailyStats} margin={{ top: 10, right: 10, left: 0, bottom: 0 }}>
                <defs>
                  <linearGradient id="recordsArea" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="5%" stopColor="#165DFF" stopOpacity={0.28} />
                    <stop offset="95%" stopColor="#165DFF" stopOpacity={0} />
                  </linearGradient>
                </defs>
                <CartesianGrid strokeDasharray="3 3" vertical={false} stroke="#E5E6EB" />
                <XAxis
                  dataKey="date"
                  tickLine={false}
                  axisLine={false}
                  tick={{ fill: '#86909C', fontSize: 12 }}
                  tickFormatter={(value: string) => value.slice(5)}
                />
                <YAxis
                  allowDecimals={false}
                  tickLine={false}
                  axisLine={false}
                  width={70}
                  tick={{ fill: '#86909C', fontSize: 12 }}
                  tickFormatter={(value: number) => formatCount(value)}
                />
                <ChartTooltip
                  labelFormatter={(value) => `日期：${value}`}
                  formatter={(value) => [formatCount(Number(value)), '读取记录']}
                />
                <Area
                  type="monotone"
                  dataKey="readRecords"
                  name="读取记录"
                  stroke="#165DFF"
                  strokeWidth={2}
                  fill="url(#recordsArea)"
                />
              </AreaChart>
            )}
          </ResponsiveContainer>
        </Card>

        <Card className={styles['bottom-row']}>
          <div className={styles['section-header']}>
            <Typography.Title heading={6} style={{ margin: 0 }}>
              最近运行
            </Typography.Title>
            {scope === 'all' ? (
              <Space size={12}>
                <Link onClick={() => navigate('/runs')}>DataX 运行</Link>
                <Link onClick={() => navigate('/pipeline-runs')}>ETL 运行</Link>
              </Space>
            ) : (
              <Link onClick={() => navigate(scope === 'etl' ? '/pipeline-runs' : '/runs')}>
                查看更多
              </Link>
            )}
          </div>
          <Table<OverviewRecentActivity>
            rowKey={(activity) => `${activity.sourceKind}-${activity.id}`}
            tableLayoutFixed
            size="small"
            columns={recentActivityColumns}
            data={recentActivities}
            loading={overview.isLoading}
            pagination={false}
            noDataElement={<span>还没有运行记录</span>}
          />
        </Card>

        <Row gutter={16} className={styles['bottom-row']}>
          <Col span={12}>
            <Card>
              <div className={styles['section-header']}>
                <Typography.Title heading={6} style={{ margin: 0 }}>
                  运行状态占比
                </Typography.Title>
                <Typography.Text type="secondary">
                  近 {data?.windowHours ?? 24} 小时
                </Typography.Text>
              </div>
              {statusData.length === 0 ? (
                <Empty description="暂无运行记录" />
              ) : (
                <div className={styles.donut}>
                  <ResponsiveContainer width="100%" height={280}>
                    <PieChart>
                      <Pie
                        data={statusData}
                        dataKey="value"
                        nameKey="type"
                        innerRadius={70}
                        outerRadius={98}
                        paddingAngle={2}
                        label={(props: { percent?: number }) =>
                          `${((props.percent ?? 0) * 100).toFixed(0)}%`
                        }
                        labelLine={false}
                      >
                        {statusData.map((item) => (
                          <Cell key={item.type} fill={item.color} />
                        ))}
                      </Pie>
                      <ChartTooltip />
                      <Legend verticalAlign="bottom" height={24} />
                    </PieChart>
                  </ResponsiveContainer>
                  <div className={styles['donut-center']}>
                    <span>运行总数</span>
                    <strong>{runTotal}</strong>
                  </div>
                </div>
              )}
            </Card>
          </Col>
          <Col span={12}>
            <Card>
              <div className={styles['section-header']}>
                <Typography.Title heading={6} style={{ margin: 0 }}>
                  运行结果
                </Typography.Title>
                <Typography.Text type="secondary">
                  近 {data?.windowHours ?? 24} 小时
                </Typography.Text>
              </div>
              <div className={styles['run-counts']}>
                {RUN_STATUS_ITEMS.map((item) => {
                  const meta = STATUS_META[item.status]
                  return (
                    <div key={item.status} className={styles['run-count']}>
                      <div
                        className={styles['run-count-icon']}
                        style={{ color: meta.color, backgroundColor: `${meta.color}1A` }}
                      >
                        {item.icon}
                      </div>
                      <div>
                        <div className={styles['run-count-label']}>{item.label}</div>
                        <div
                          className={styles['run-count-value']}
                          style={{ color: meta.color }}
                        >
                          {data?.statusCounts?.[item.status] ?? 0}
                        </div>
                      </div>
                    </div>
                  )
                })}
              </div>
            </Card>
          </Col>
        </Row>
      </div>

      <div className={styles.right}>
        <Card>
          <div className={styles['section-header']}>
            <Typography.Title heading={6} style={{ margin: 0 }}>
              快捷入口
            </Typography.Title>
          </div>
          <div className={styles.shortcuts}>
            {shortcuts.map((shortcut) => (
              <div
                key={shortcut.title}
                className={styles.shortcut}
                onClick={() => navigate(shortcut.path)}
              >
                <div className={styles['shortcut-icon']}>{shortcut.icon}</div>
                <div className={styles['shortcut-title']}>{shortcut.title}</div>
              </div>
            ))}
          </div>
        </Card>

        <Card className={styles['right-card']}>
          <div className={styles['section-header']}>
            <Typography.Title heading={6} style={{ margin: 0 }}>
              失败 Top
            </Typography.Title>
            <Typography.Text type="secondary">近 7 天</Typography.Text>
          </div>
          {failedTargets.length === 0 ? (
            <Empty description="近 7 天没有失败" />
          ) : (
            failedTargets.map((target) => (
              <div
                key={`${target.sourceKind}-${target.entityId}`}
                className={styles['service-line']}
              >
                <Space size={6} style={{ minWidth: 0 }}>
                  <Tag color={SOURCE_META[target.sourceKind].color}>
                    {SOURCE_META[target.sourceKind].label}
                  </Tag>
                  <Link
                    onClick={() =>
                      navigate(
                        target.sourceKind === 'pipeline'
                          ? `/pipelines/${target.entityId}`
                          : `/sync-jobs/${target.entityId}`,
                      )
                    }
                    style={{
                      maxWidth: 124,
                      overflow: 'hidden',
                      whiteSpace: 'nowrap',
                      textOverflow: 'ellipsis',
                    }}
                  >
                    {target.name}
                  </Link>
                </Space>
                <Tag color="red">{target.failures} 次</Tag>
              </div>
            ))
          )}
        </Card>

        <Card className={styles['right-card']}>
          <Typography.Title heading={6} style={{ marginTop: 0 }}>
            系统信息
          </Typography.Title>
          <div className={styles['service-line']}>
            <span>服务状态</span>
            <Tag color={healthLabel.color as 'green' | 'red' | 'gray'}>{healthLabel.text}</Tag>
          </div>
          <div className={styles['service-line']}>
            <span>服务版本</span>
            <span>{health.data?.version ?? '-'}</span>
          </div>
          <div className={styles['service-line']}>
            <span>DataX 版本</span>
            <span>{health.data?.dataxVersion ?? '-'}</span>
          </div>
          <div className={styles['service-line']}>
            <span>当前账号</span>
            <span>{me.data?.username ?? '-'}</span>
          </div>
        </Card>

        <Card className={styles['right-card']}>
          <div className={styles['section-header']}>
            <Typography.Title heading={6} style={{ margin: 0 }}>
              文档中心
            </Typography.Title>
          </div>
          <div className={styles.docs}>
            {DOC_LINKS.map((doc) => (
              <Link key={doc.title} className={styles['docs-link']} href={doc.href} target="_blank">
                <IconFile style={{ marginRight: 4 }} />
                {doc.title}
              </Link>
            ))}
          </div>
        </Card>
      </div>
    </div>
  )
}
