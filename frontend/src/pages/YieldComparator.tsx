import { useEffect, useMemo, useState } from 'react'
import {
  Bar,
  BarChart,
  CartesianGrid,
  Cell,
  Legend,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { api, type YieldSnapshot } from '../lib/api'
import ProtocolBadge from '../components/ProtocolBadge'

type ProtocolKey = 'etherfi' | 'lido' | 'rocketpool'
type RangeDays = 7 | 30

interface CurrentRow {
  protocol: ProtocolKey
  label: string
  apy: number
  isBest: boolean
  deltaFromBest: number
}

interface HistoryPoint {
  date: string
  timestamp: number
  etherfi?: number
  lido?: number
  rocketpool?: number
}

const PROTOCOLS: Array<{ key: ProtocolKey; label: string; color: string }> = [
  { key: 'etherfi', label: 'Ether.fi', color: '#00ff87' },
  { key: 'lido', label: 'Lido', color: '#3b82f6' },
  { key: 'rocketpool', label: 'Rocket Pool', color: '#f97316' },
]

function formatChartDate(date: string) {
  return new Date(date).toLocaleDateString('en-US', { month: 'short', day: 'numeric' })
}

function mergeHistory(
  etherfiHistory: YieldSnapshot[],
  lidoHistory: YieldSnapshot[],
  rocketPoolHistory: YieldSnapshot[],
) {
  const merged = new Map<string, HistoryPoint>()

  const insert = (history: YieldSnapshot[], protocol: ProtocolKey) => {
    for (const snapshot of history) {
      const dayKey = snapshot.fetched_at.slice(0, 10)
      const current = merged.get(dayKey) ?? {
        date: formatChartDate(snapshot.fetched_at),
        timestamp: new Date(snapshot.fetched_at).getTime(),
      }
      current[protocol] = snapshot.apy
      merged.set(dayKey, current)
    }
  }

  insert(etherfiHistory, 'etherfi')
  insert(lidoHistory, 'lido')
  insert(rocketPoolHistory, 'rocketpool')

  return Array.from(merged.values()).sort((left, right) => left.timestamp - right.timestamp)
}

export default function YieldComparator() {
  const [range, setRange] = useState<RangeDays>(30)
  const [currentRows, setCurrentRows] = useState<CurrentRow[]>([])
  const [historyData, setHistoryData] = useState<HistoryPoint[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let cancelled = false

    async function loadComparator() {
      setLoading(true)
      setError(null)

      try {
        const [current, etherfiHistory, lidoHistory, rocketPoolHistory] = await Promise.all([
          api.yields.getCurrent(),
          api.yields.getHistory('etherfi', range),
          api.yields.getHistory('lido', range),
          api.yields.getHistory('rocketpool', range),
        ])

        if (cancelled) return

        const bestApy =
          current.data.find(snapshot => snapshot.protocol === current.best)?.apy ??
          Math.max(...current.data.map(snapshot => snapshot.apy))

        const rows = PROTOCOLS.map(({ key, label }) => {
          const snapshot = current.data.find(entry => entry.protocol === key)
          const apy = snapshot?.apy ?? 0
          return {
            protocol: key,
            label,
            apy,
            isBest: key === current.best,
            deltaFromBest: apy - bestApy,
          }
        })

        setCurrentRows(rows)
        setHistoryData(
          mergeHistory(
            etherfiHistory.history,
            lidoHistory.history,
            rocketPoolHistory.history,
          ),
        )
      } catch (loadError) {
        if (!cancelled) {
          setError(loadError instanceof Error ? loadError.message : 'Failed to load yield comparison')
        }
      } finally {
        if (!cancelled) {
          setLoading(false)
        }
      }
    }

    void loadComparator()

    return () => {
      cancelled = true
    }
  }, [range])

  const barData = useMemo(
    () =>
      currentRows.map(row => ({
        protocol: row.label,
        apy: row.apy,
        color: PROTOCOLS.find(protocol => protocol.key === row.protocol)?.color ?? '#64748b',
      })),
    [currentRows],
  )

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-2 sm:flex-row sm:items-end sm:justify-between">
        <div>
          <h1 className="text-xl font-semibold text-slate-100">Yield Comparator</h1>
          <p className="text-sm text-muted">
            Compare current ETH staking yields and recent APY trends across major protocols.
          </p>
        </div>
        {error ? <p className="text-sm text-accent-red">{error}</p> : null}
      </div>

      <section className="rounded-lg border border-bg-tertiary bg-bg-secondary">
        <div className="border-b border-bg-tertiary px-5 py-4">
          <h2 className="text-sm font-medium uppercase tracking-[0.2em] text-muted">Current APY</h2>
        </div>
        <div className="overflow-x-auto">
          <table className="min-w-full text-left">
            <thead className="border-b border-bg-tertiary text-xs uppercase tracking-[0.2em] text-muted">
              <tr>
                <th className="px-5 py-3 font-medium">Protocol</th>
                <th className="px-5 py-3 font-medium">APY</th>
                <th className="px-5 py-3 font-medium">vs Best</th>
              </tr>
            </thead>
            <tbody>
              {currentRows.map(row => (
                <tr key={row.protocol} className="border-b border-bg-tertiary/80 last:border-b-0">
                  <td className="px-5 py-4">
                    <ProtocolBadge protocol={row.protocol} />
                  </td>
                  <td className="px-5 py-4 font-mono text-base text-slate-100">
                    {row.apy.toFixed(2)}%
                  </td>
                  <td className="px-5 py-4 font-mono text-sm">
                    {row.isBest ? (
                      <span className="inline-flex rounded border border-accent bg-accent px-2 py-1 font-sans text-xs font-bold uppercase tracking-[0.2em] text-bg-primary">
                        Best
                      </span>
                    ) : (
                      <span className="text-accent-red">{row.deltaFromBest.toFixed(2)}%</span>
                    )}
                  </td>
                </tr>
              ))}
              {!loading && currentRows.length === 0 ? (
                <tr>
                  <td colSpan={3} className="px-5 py-6 text-center text-sm text-muted">
                    No yield data available.
                  </td>
                </tr>
              ) : null}
            </tbody>
          </table>
        </div>
      </section>

      <section className="rounded-lg border border-bg-tertiary bg-bg-secondary p-5">
        <h2 className="mb-4 text-sm font-medium uppercase tracking-[0.2em] text-muted">
          Current APY Comparison
        </h2>
        <ResponsiveContainer width="100%" height={280}>
          <BarChart data={barData}>
            <CartesianGrid stroke="#1e293b" vertical={false} />
            <XAxis dataKey="protocol" tick={{ fill: '#64748b', fontSize: 12 }} />
            <YAxis tick={{ fill: '#64748b', fontSize: 12 }} unit="%" />
            <Tooltip
              formatter={(value: number) => [`${value.toFixed(2)}%`, 'APY']}
              contentStyle={{
                backgroundColor: '#0f172a',
                border: '1px solid #1e293b',
                borderRadius: 8,
                color: '#e2e8f0',
              }}
              labelStyle={{ color: '#e2e8f0' }}
            />
            <Bar dataKey="apy" radius={[4, 4, 0, 0]}>
              {barData.map(entry => (
                <Cell key={entry.protocol} fill={entry.color} />
              ))}
            </Bar>
          </BarChart>
        </ResponsiveContainer>
      </section>

      <section className="rounded-lg border border-bg-tertiary bg-bg-secondary p-5">
        <div className="mb-4 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <h2 className="text-sm font-medium uppercase tracking-[0.2em] text-muted">
            Historical Comparison
          </h2>
          <div className="inline-flex rounded border border-bg-tertiary p-1">
            {[7, 30].map(days => {
              const selected = range === days
              return (
                <button
                  key={days}
                  type="button"
                  onClick={() => setRange(days as RangeDays)}
                  className={`rounded px-3 py-1.5 font-mono text-sm transition-colors ${
                    selected
                      ? 'bg-accent text-bg-primary'
                      : 'text-muted hover:bg-bg-tertiary hover:text-slate-100'
                  }`}
                >
                  {days}D
                </button>
              )
            })}
          </div>
        </div>

        <ResponsiveContainer width="100%" height={320}>
          <LineChart data={historyData}>
            <CartesianGrid stroke="#1e293b" strokeDasharray="3 3" />
            <XAxis dataKey="date" tick={{ fill: '#64748b', fontSize: 12 }} />
            <YAxis tick={{ fill: '#64748b', fontSize: 12 }} unit="%" />
            <Tooltip
              contentStyle={{
                backgroundColor: '#0f172a',
                border: '1px solid #1e293b',
                borderRadius: 8,
                color: '#e2e8f0',
              }}
              labelStyle={{ color: '#e2e8f0' }}
              formatter={(value: number | string | Array<number | string>, name: string) => {
                const numeric = typeof value === 'number' ? value : Number(value)
                return [`${numeric.toFixed(2)}%`, name]
              }}
            />
            <Legend wrapperStyle={{ color: '#e2e8f0' }} />
            <Line type="monotone" dataKey="etherfi" name="Ether.fi" stroke="#00ff87" strokeWidth={2} dot={false} />
            <Line type="monotone" dataKey="lido" name="Lido" stroke="#3b82f6" strokeWidth={2} dot={false} />
            <Line
              type="monotone"
              dataKey="rocketpool"
              name="Rocket Pool"
              stroke="#f97316"
              strokeWidth={2}
              dot={false}
            />
          </LineChart>
        </ResponsiveContainer>
      </section>
    </div>
  )
}
