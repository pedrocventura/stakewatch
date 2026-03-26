const AGGREGATOR_URL = (import.meta.env.VITE_AGGREGATOR_URL as string | undefined) ?? 'http://localhost:8082'
const TRACKER_URL    = (import.meta.env.VITE_TRACKER_URL    as string | undefined) ?? 'http://localhost:8081'

export interface YieldSnapshot { protocol: string; apy: number; fetched_at: string }
export interface YieldsCurrentResponse { data: YieldSnapshot[]; best: string }
export interface YieldsHistoryResponse { protocol: string; history: YieldSnapshot[] }
export interface WalletPosition {
  address: string; total_deposited_eth: number; total_withdrawn_eth: number
  net_position_eth: number; event_count: number
}
export interface StakingEvent {
  type: 'deposit' | 'withdraw'; wallet: string; amount_eth: number
  tx_hash: string; block: number; timestamp?: string
}

async function apiFetch<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    const body = await res.json().catch(() => ({ message: res.statusText })) as { message: string }
    throw new Error(body.message ?? res.statusText)
  }
  return res.json() as Promise<T>
}

export const api = {
  yields: {
    getCurrent: () => apiFetch<YieldsCurrentResponse>(`${AGGREGATOR_URL}/v1/yields/current`),
    getHistory: (protocol: string, days = 30) =>
      apiFetch<YieldsHistoryResponse>(`${AGGREGATOR_URL}/v1/yields/history?protocol=${protocol}&days=${days}`),
  },
  wallets: {
    register: (address: string) =>
      apiFetch<{ address: string; registered_at: string }>(`${TRACKER_URL}/v1/wallets`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ address }),
      }),
    getPosition: (address: string) => apiFetch<WalletPosition>(`${TRACKER_URL}/v1/wallets/${address}/position`),
  },
}
