import { useCallback, useEffect, useState } from 'react'
import StatCard from '../components/StatCard'
import { useSSE } from '../hooks/useSSE'
import { useWallet } from '../hooks/useWallet'
import { api, type StakingEvent, type WalletPosition } from '../lib/api'

const TRACKER_URL = (import.meta.env.VITE_TRACKER_URL as string | undefined) ?? 'http://localhost:8081'
const ETH_ADDRESS_REGEX = /^0x[0-9a-fA-F]{40}$/

function truncateAddress(address: string) {
  return `${address.slice(0, 6)}...${address.slice(-4)}`
}

function formatRelativeTime(timestamp?: string) {
  if (!timestamp) return 'just now'

  const eventTime = new Date(timestamp).getTime()
  if (Number.isNaN(eventTime)) return 'just now'

  const seconds = Math.max(0, Math.floor((Date.now() - eventTime) / 1000))
  if (seconds < 60) return `${seconds}s ago`

  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return `${minutes}m ago`

  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours}h ago`

  return `${Math.floor(hours / 24)}d ago`
}

export default function WalletTracker() {
  const [address, setAddress] = useState('')
  const [trackedAddress, setTrackedAddress] = useState<string | null>(null)
  const [position, setPosition] = useState<WalletPosition | null>(null)
  const [events, setEvents] = useState<StakingEvent[]>([])
  const [submitting, setSubmitting] = useState(false)
  const [formError, setFormError] = useState<string | null>(null)

  const {
    address: connectedAddress,
    connected,
    connecting,
    error: walletError,
    connect,
  } = useWallet()

  useEffect(() => {
    if (connected && connectedAddress) {
      setAddress(connectedAddress)
      setFormError(null)
    }
  }, [connected, connectedAddress])

  const handleTrackWallet = useCallback(async () => {
    const normalizedAddress = address.trim()

    if (!ETH_ADDRESS_REGEX.test(normalizedAddress)) {
      setFormError('Enter a valid Ethereum address')
      return
    }

    setSubmitting(true)
    setFormError(null)

    try {
      await api.wallets.register(normalizedAddress)
      const walletPosition = await api.wallets.getPosition(normalizedAddress)
      setTrackedAddress(normalizedAddress)
      setPosition(walletPosition)
      setEvents([])
    } catch (error) {
      setFormError(error instanceof Error ? error.message : 'Failed to track wallet')
    } finally {
      setSubmitting(false)
    }
  }, [address])

  const handleEventMessage = useCallback((event: StakingEvent) => {
    setEvents(previous => [event, ...previous].slice(0, 50))
  }, [])

  const { connected: sseConnected, error: sseError } = useSSE<StakingEvent>({
    url: trackedAddress ? `${TRACKER_URL}/v1/wallets/${trackedAddress}/stream` : `${TRACKER_URL}/v1/wallets/stream`,
    enabled: trackedAddress !== null,
    onMessage: handleEventMessage,
  })

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-2 sm:flex-row sm:items-end sm:justify-between">
        <div>
          <h1 className="text-xl font-semibold text-slate-100">Wallet Tracker</h1>
          <p className="text-sm text-muted">
            Register a wallet, inspect net ETH position, and follow live staking events.
          </p>
        </div>
        {walletError ? <p className="text-sm text-accent-red">{walletError}</p> : null}
      </div>

      <section className="rounded-lg border border-bg-tertiary bg-bg-secondary p-5">
        <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_auto_auto]">
          <label className="space-y-2">
            <span className="text-xs font-medium uppercase tracking-[0.2em] text-muted">
              Ethereum Address
            </span>
            <input
              value={address}
              onChange={event => setAddress(event.target.value)}
              placeholder="0x..."
              className="w-full rounded border border-bg-tertiary bg-bg-primary px-4 py-3 font-mono text-sm text-slate-100 outline-none transition-colors placeholder:text-muted focus:border-accent"
            />
          </label>

          <button
            type="button"
            onClick={() => void handleTrackWallet()}
            disabled={submitting}
            className="self-end rounded border border-accent px-4 py-3 font-medium text-accent transition-colors hover:bg-accent hover:text-bg-primary disabled:cursor-not-allowed disabled:opacity-60"
          >
            {submitting ? 'Tracking...' : 'Track Wallet'}
          </button>

          <button
            type="button"
            onClick={() => void connect()}
            disabled={connecting}
            className="self-end rounded border border-bg-tertiary px-4 py-3 font-medium text-slate-100 transition-colors hover:border-accent hover:text-accent disabled:cursor-not-allowed disabled:opacity-60"
          >
            {connecting ? 'Connecting...' : 'Connect MetaMask'}
          </button>
        </div>

        {formError ? <p className="mt-3 text-sm text-accent-red">{formError}</p> : null}
        {trackedAddress ? (
          <p className="mt-3 font-mono text-sm text-muted">Tracking {trackedAddress}</p>
        ) : null}
      </section>

      {position ? (
        <section className="space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-sm font-medium uppercase tracking-[0.2em] text-muted">Position</h2>
            <p className="font-mono text-sm text-muted">{position.event_count} indexed events</p>
          </div>

          <div className="grid gap-4 md:grid-cols-3">
            <StatCard
              label="Total Deposited"
              value={position.total_deposited_eth.toFixed(4)}
              unit="ETH"
              mono
            />
            <StatCard
              label="Total Withdrawn"
              value={position.total_withdrawn_eth.toFixed(4)}
              unit="ETH"
              mono
            />
            <StatCard
              label="Net Position"
              value={position.net_position_eth.toFixed(4)}
              unit="ETH"
              mono
              highlight={position.net_position_eth >= 0}
            />
          </div>
        </section>
      ) : null}

      <section className="rounded-lg border border-bg-tertiary bg-bg-secondary p-5">
        <div className="mb-4 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex items-center gap-2">
            <span
              className={`h-2.5 w-2.5 rounded-full ${
                sseConnected ? 'bg-accent animate-pulse-dot' : 'bg-accent-red'
              }`}
            />
            <h2 className="text-sm font-medium uppercase tracking-[0.2em] text-muted">Live Stream</h2>
          </div>
          <p className={`font-mono text-xs ${sseConnected ? 'text-accent' : 'text-accent-red'}`}>
            {trackedAddress ? (sseConnected ? 'Live' : 'Reconnecting...') : 'Track a wallet to begin'}
          </p>
        </div>

        {sseError && trackedAddress ? <p className="mb-3 text-sm text-accent-red">{sseError}</p> : null}

        {events.length === 0 ? (
          <p className="font-mono text-sm text-muted">
            {trackedAddress ? 'Waiting for wallet events...' : 'No wallet selected.'}
          </p>
        ) : (
          <div className="max-h-96 space-y-2 overflow-y-auto">
            {events.map(event => (
              <div
                key={`${event.tx_hash}-${event.block}-${event.type}`}
                className="grid gap-2 rounded border border-bg-tertiary px-4 py-3 font-mono text-sm text-slate-100 md:grid-cols-[auto_minmax(0,1fr)_auto_auto_auto]"
              >
                <span
                  className={`inline-flex w-fit rounded px-2 py-1 text-xs font-bold uppercase tracking-[0.2em] ${
                    event.type === 'deposit'
                      ? 'bg-accent/10 text-accent'
                      : 'bg-accent-red/10 text-accent-red'
                  }`}
                >
                  {event.type}
                </span>
                <span className="text-muted">{truncateAddress(event.wallet)}</span>
                <span className={event.type === 'deposit' ? 'text-accent' : 'text-accent-red'}>
                  {event.amount_eth.toFixed(4)} ETH
                </span>
                <span className="text-muted">block {event.block}</span>
                <span className="text-muted">{formatRelativeTime(event.timestamp)}</span>
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  )
}
