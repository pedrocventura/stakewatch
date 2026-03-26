import { useEffect, useState, useCallback } from 'react'
import { LineChart, Line, XAxis, YAxis, CartesianGrid, Tooltip, Legend, ResponsiveContainer } from 'recharts'
import { api, type YieldSnapshot, type StakingEvent } from '../lib/api'
import { useSSE } from '../hooks/useSSE'
import StatCard from '../components/StatCard'

const TRACKER_URL = (import.meta.env.VITE_TRACKER_URL as string | undefined) ?? 'http://localhost:8081'
const DEMO_WALLET = '0xd8da6bf26964af9d7eed9e03e53415d37aa96045'

function formatDate(s: string) { return new Date(s).toLocaleDateString('en-US', { month: 'short', day: 'numeric' }) }
function truncate(addr: string) { return addr.slice(0, 6) + '...' + addr.slice(-4) }

export default function Dashboard() {
  const [current, setCurrent] = useState<{ etherfi: number; lido: number; rocketpool: number } | null>(null)
  const [chartData, setChartData] = useState<Array<{ date: string; etherfi?: number; lido?: number; rocketpool?: number }>>([])
  const [events, setEvents] = useState<StakingEvent[]>([])
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    Promise.all([
      api.yields.getCurrent(),
      api.yields.getHistory('etherfi', 30),
      api.yields.getHistory('lido', 30),
      api.yields.getHistory('rocketpool', 30),
    ]).then(([cur, eth, lido, rp]) => {
      const byProtocol = cur.data.reduce((acc, s) => ({ ...acc, [s.protocol]: s.apy }), {} as Record<string, number>)
      setCurrent({ etherfi: byProtocol.etherfi ?? 0, lido: byProtocol.lido ?? 0, rocketpool: byProtocol.rocketpool ?? 0 })

      const dateMap = new Map<string, { date: string; etherfi?: number; lido?: number; rocketpool?: number }>()
      const merge = (snaps: YieldSnapshot[], key: 'etherfi' | 'lido' | 'rocketpool') => {
        for (const s of snaps) {
          const d = formatDate(s.fetched_at)
          const entry = dateMap.get(d) ?? { date: d }
          entry[key] = s.apy
          dateMap.set(d, entry)
        }
      }
      merge(eth.history, 'etherfi'); merge(lido.history, 'lido'); merge(rp.history, 'rocketpool')
      setChartData(Array.from(dateMap.values()).sort((a, b) => a.date.localeCompare(b.date)))
    }).catch(e => setError((e as Error).message))
  }, [])

  const onMessage = useCallback((e: StakingEvent) => {
    setEvents(prev => [e, ...prev].slice(0, 50))
  }, [])

  const { connected } = useSSE<StakingEvent>({
    url: `${TRACKER_URL}/v1/wallets/${DEMO_WALLET}/stream`,
    onMessage,
  })

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold">Dashboard</h1>
        {error && <p className="text-accent-red text-sm">{error}</p>}
      </div>

      <div className="grid grid-cols-3 gap-4">
        <StatCard label="Ether.fi APY" value={current ? current.etherfi.toFixed(2) : '—'} unit="%" highlight mono />
        <StatCard label="Lido APY" value={current ? current.lido.toFixed(2) : '—'} unit="%" mono />
        <StatCard label="Rocket Pool APY" value={current ? current.rocketpool.toFixed(2) : '—'} unit="%" mono />
      </div>

      {chartData.length > 0 && (
        <div className="bg-bg-secondary border border-bg-tertiary rounded-lg p-5">
          <h2 className="text-sm font-medium text-muted uppercase tracking-wider mb-4">APY — 30 Days</h2>
          <ResponsiveContainer width="100%" height={280}>
            <LineChart data={chartData}>
              <CartesianGrid strokeDasharray="3 3" stroke="#1e293b" />
              <XAxis dataKey="date" tick={{ fill: '#64748b', fontSize: 11 }} />
              <YAxis tick={{ fill: '#64748b', fontSize: 11 }} unit="%" domain={['auto', 'auto']} />
              <Tooltip contentStyle={{ background: '#0f172a', border: '1px solid #1e293b', borderRadius: 6 }} labelStyle={{ color: '#e2e8f0' }} />
              <Legend />
              <Line type="monotone" dataKey="etherfi" stroke="#00ff87" strokeWidth={2} dot={false} name="Ether.fi" />
              <Line type="monotone" dataKey="lido" stroke="#3b82f6" strokeWidth={2} dot={false} name="Lido" />
              <Line type="monotone" dataKey="rocketpool" stroke="#f97316" strokeWidth={2} dot={false} name="Rocket Pool" />
            </LineChart>
          </ResponsiveContainer>
        </div>
      )}

      <div className="bg-bg-secondary border border-bg-tertiary rounded-lg p-5">
        <div className="flex items-center gap-2 mb-4">
          <span className={`w-2 h-2 rounded-full ${connected ? 'bg-accent animate-pulse-dot' : 'bg-muted'}`} />
          <h2 className="text-sm font-medium text-muted uppercase tracking-wider">Live Events</h2>
        </div>
        {events.length === 0 ? (
          <p className="text-muted text-sm font-mono">Waiting for events...</p>
        ) : (
          <div className="space-y-2 max-h-80 overflow-y-auto">
            {events.map((e, i) => (
              <div key={i} className="flex items-center gap-4 text-sm font-mono border-b border-bg-tertiary pb-2">
                <span className={`px-2 py-0.5 rounded text-xs font-bold uppercase ${e.type === 'deposit' ? 'bg-accent/10 text-accent' : 'bg-accent-red/10 text-accent-red'}`}>
                  {e.type}
                </span>
                <span className="text-muted">{truncate(e.wallet)}</span>
                <span className={e.type === 'deposit' ? 'text-accent' : 'text-accent-red'}>
                  {e.type === 'deposit' ? '+' : '-'}{e.amount_eth.toFixed(4)} ETH
                </span>
                <span className="text-muted ml-auto">block {e.block}</span>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}
