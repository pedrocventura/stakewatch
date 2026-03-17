# Spec 06 — Frontend

## What to build

`frontend/` — React 18 + TypeScript + Vite app with three pages: Dashboard, Yield Comparator, Wallet Tracker.

---

## File Structure

```
frontend/
├── src/
│   ├── pages/
│   │   ├── Dashboard.tsx
│   │   ├── YieldComparator.tsx
│   │   └── WalletTracker.tsx
│   ├── components/
│   │   ├── Layout.tsx
│   │   ├── NavBar.tsx
│   │   ├── EventFeed.tsx
│   │   ├── StatCard.tsx
│   │   └── ProtocolBadge.tsx
│   ├── hooks/
│   │   ├── useSSE.ts
│   │   └── useWallet.ts
│   └── lib/
│       └── api.ts
├── index.html
├── package.json
├── tsconfig.json
├── vite.config.ts
├── tailwind.config.ts
└── Dockerfile
```

---

## Visual Design System

**Theme**: dark, fintech/crypto terminal aesthetic. Think Bloomberg Terminal, not a web3 startup landing page.

```css
/* globals.css */
:root {
  --bg-primary:   #0a0f1e;    /* deep navy — main background */
  --bg-secondary: #0f172a;    /* slightly lighter — cards */
  --bg-tertiary:  #1e293b;    /* borders, table rows, hover states */
  --accent:       #00ff87;    /* neon green — positive values, CTAs, live indicators */
  --accent-red:   #ff4d6d;    /* red — negative values, errors */
  --text-primary: #e2e8f0;    /* near-white — main text */
  --text-muted:   #64748b;    /* muted — labels, secondary info */
  --border:       #1e293b;
}
```

**Typography**:
- `JetBrains Mono` — all numbers, ETH amounts, addresses, percentages, timestamps
- `Inter` — all prose text, labels, navigation

**No gradients**. No purple. Borders over shadows. Monospace numbers everywhere.

**Live indicator**: a pulsing green dot (CSS animation) next to real-time data.

---

## package.json dependencies

```json
{
  "dependencies": {
    "react": "^18.3.0",
    "react-dom": "^18.3.0",
    "react-router-dom": "^6.22.0",
    "recharts": "^2.12.0",
    "ethers": "^6.11.0"
  },
  "devDependencies": {
    "@types/react": "^18.3.0",
    "@types/react-dom": "^18.3.0",
    "@vitejs/plugin-react": "^4.3.0",
    "autoprefixer": "^10.4.19",
    "postcss": "^8.4.38",
    "tailwindcss": "^3.4.3",
    "typescript": "^5.4.0",
    "vite": "^5.2.0"
  }
}
```

No shadcn/ui — keep it pure Tailwind for simplicity and to show CSS skill.

---

## File: `frontend/src/lib/api.ts`

Typed fetch wrapper for all backend APIs:

```typescript
const AGGREGATOR_URL = import.meta.env.VITE_AGGREGATOR_URL ?? 'http://localhost:8080'
const TRACKER_URL    = import.meta.env.VITE_TRACKER_URL    ?? 'http://localhost:8081'

export interface YieldSnapshot {
  protocol:   string
  apy:        number
  fetched_at: string
}

export interface YieldsCurrentResponse {
  data: YieldSnapshot[]
  best: string
}

export interface YieldsHistoryResponse {
  protocol: string
  history:  YieldSnapshot[]
}

export interface WalletPosition {
  address:             string
  total_deposited_eth: number
  total_withdrawn_eth: number
  net_position_eth:    number
  event_count:         number
}

export interface StakingEvent {
  type:       'deposit' | 'withdraw'
  wallet:     string
  amount_eth: number
  tx_hash:    string
  block:      number
}

// throws on non-2xx responses with the error body as message
async function apiFetch<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    const body = await res.json().catch(() => ({ message: res.statusText }))
    throw new Error(body.message ?? res.statusText)
  }
  return res.json() as Promise<T>
}

export const api = {
  yields: {
    getCurrent: () =>
      apiFetch<YieldsCurrentResponse>(`${AGGREGATOR_URL}/v1/yields/current`),

    getHistory: (protocol: string, days = 30) =>
      apiFetch<YieldsHistoryResponse>(
        `${AGGREGATOR_URL}/v1/yields/history?protocol=${protocol}&days=${days}`
      ),
  },

  wallets: {
    register: (address: string) =>
      apiFetch<{ address: string; registered_at: string }>(
        `${TRACKER_URL}/v1/wallets`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ address }),
        }
      ),

    getPosition: (address: string) =>
      apiFetch<WalletPosition>(`${TRACKER_URL}/v1/wallets/${address}/position`),
  },
}
```

---

## File: `frontend/src/hooks/useSSE.ts`

Generic SSE hook:

```typescript
import { useEffect, useRef, useState } from 'react'

interface UseSSEOptions<T> {
  url: string
  enabled?: boolean
  onMessage?: (event: T) => void
}

export function useSSE<T>({ url, enabled = true, onMessage }: UseSSEOptions<T>) {
  const [connected, setConnected] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const esRef = useRef<EventSource | null>(null)

  useEffect(() => {
    if (!enabled) return

    const es = new EventSource(url)
    esRef.current = es

    es.addEventListener('connected', () => setConnected(true))
    es.addEventListener('event', (e: MessageEvent) => {
      try {
        const data = JSON.parse(e.data) as T
        onMessage?.(data)
      } catch {
        // ignore parse errors
      }
    })
    es.onerror = () => {
      setConnected(false)
      setError('SSE connection lost, reconnecting...')
    }

    return () => {
      es.close()
      esRef.current = null
    }
  }, [url, enabled])

  return { connected, error }
}
```

---

## File: `frontend/src/hooks/useWallet.ts`

MetaMask integration via ethers.js v6:

```typescript
import { useState, useCallback } from 'react'
import { BrowserProvider } from 'ethers'

interface WalletState {
  address: string | null
  connected: boolean
  connecting: boolean
  error: string | null
}

export function useWallet() {
  const [state, setState] = useState<WalletState>({
    address: null,
    connected: false,
    connecting: false,
    error: null,
  })

  const connect = useCallback(async () => {
    if (!window.ethereum) {
      setState(s => ({ ...s, error: 'MetaMask not installed' }))
      return
    }

    setState(s => ({ ...s, connecting: true, error: null }))

    try {
      const provider = new BrowserProvider(window.ethereum)
      const accounts = await provider.send('eth_requestAccounts', [])
      setState({
        address: accounts[0] as string,
        connected: true,
        connecting: false,
        error: null,
      })
    } catch (err) {
      setState(s => ({
        ...s,
        connecting: false,
        error: err instanceof Error ? err.message : 'Connection failed',
      }))
    }
  }, [])

  const disconnect = useCallback(() => {
    setState({ address: null, connected: false, connecting: false, error: null })
  }, [])

  return { ...state, connect, disconnect }
}
```

---

## Page: `frontend/src/pages/Dashboard.tsx`

Layout: 2-column grid on desktop, single column mobile.

**Row 1 — Stat cards** (3 cards):
- "Total Events Indexed" — fetched from aggregator or tracker (use `/v1/yields/current` for now, can expand later)
- "Events Last 24h" — same data source
- "Ether.fi APY" — from `/v1/yields/current`, highlighted in `--accent` green

**Row 2 — APY Chart** (full width):
- `LineChart` from recharts
- Lines: etherfi (green `#00ff87`), lido (blue `#3b82f6`), rocketpool (orange `#f97316`)
- X-axis: dates, Y-axis: APY %
- Data: `/v1/yields/history?protocol=etherfi&days=30` for each protocol (3 parallel fetches)
- Custom tooltip showing all three protocols at the hovered date

**Row 3 — Live Event Feed** (full width):
- Heading: "Live Events" with pulsing green dot
- `useSSE` hook connecting to tracker SSE (hardcoded to a demo wallet or a well-known Ether.fi wallet address for display purposes)
- Each event row: event type badge (DEPOSIT green / WITHDRAW red), wallet address (truncated, JetBrains Mono), amount in ETH, block number, time ago
- Max 50 events shown, oldest drop off as new ones arrive

```typescript
// Data fetching pattern — use Promise.all
const [yields, ethHistory, lidoHistory, rpHistory] = await Promise.all([
  api.yields.getCurrent(),
  api.yields.getHistory('etherfi', 30),
  api.yields.getHistory('lido', 30),
  api.yields.getHistory('rocketpool', 30),
])
```

---

## Page: `frontend/src/pages/YieldComparator.tsx`

**Section 1 — Current APY Table**:

| Protocol    | APY    | vs Best |
|-------------|--------|---------|
| Ether.fi    | 4.32%  | BEST    |
| Lido        | 3.98%  | -0.34%  |
| Rocket Pool | 3.75%  | -0.57%  |

- "BEST" badge: green background, bold
- Negative delta: red text
- All percentages in JetBrains Mono

**Section 2 — Bar Chart** (current APY side by side):
- `BarChart` from recharts
- One bar per protocol, colors matching the dashboard

**Section 3 — Historical Comparison**:
- Toggle buttons: 7D / 30D
- `LineChart` with all 3 protocols, same colors as Dashboard

---

## Page: `frontend/src/pages/WalletTracker.tsx`

**Section 1 — Wallet Input**:
- Text input for Ethereum address
- "Track Wallet" button → calls `api.wallets.register(address)` → then `api.wallets.getPosition(address)` → shows position
- "Connect MetaMask" button → `useWallet().connect()` → auto-fills input with connected address

**Section 2 — Position Card** (shown after wallet is tracked):
- 3 stat cards: Total Deposited / Total Withdrawn / Net Position — all in ETH, JetBrains Mono
- Event count

**Section 3 — Live Stream**:
- `useSSE` hook pointing to `/v1/wallets/:address/stream`
- Same event row format as Dashboard feed
- Connection status indicator: green dot "Live" / red dot "Reconnecting..."

---

## Component: `StatCard.tsx`

```typescript
interface StatCardProps {
  label: string
  value: string
  unit?: string
  trend?: 'up' | 'down' | 'neutral'
  mono?: boolean  // use JetBrains Mono for value
}
```

---

## Routing (`src/main.tsx`)

```typescript
import { createBrowserRouter, RouterProvider } from 'react-router-dom'

const router = createBrowserRouter([
  {
    path: '/',
    element: <Layout />,
    children: [
      { index: true,       element: <Dashboard /> },
      { path: 'compare',   element: <YieldComparator /> },
      { path: 'wallet',    element: <WalletTracker /> },
    ],
  },
])
```

---

## NavBar

```
[ DeFi Analytics ]    Dashboard    Yield Compare    Wallet Tracker    [● LIVE]
```

- Left: logo text in accent green, JetBrains Mono
- Center: nav links, active link gets accent underline
- Right: pulsing green dot with "LIVE" text (always visible — indicates the platform is live)

---

## `tailwind.config.ts`

```typescript
export default {
  content: ['./src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      colors: {
        'bg-primary':   '#0a0f1e',
        'bg-secondary': '#0f172a',
        'bg-tertiary':  '#1e293b',
        'accent':       '#00ff87',
        'accent-red':   '#ff4d6d',
      },
      fontFamily: {
        mono: ['JetBrains Mono', 'monospace'],
        sans: ['Inter', 'sans-serif'],
      },
    },
  },
}
```

Load fonts in `index.html` via Google Fonts (Inter + JetBrains Mono).

---

## `vite.config.ts`

```typescript
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      '/api/aggregator': {
        target: 'http://localhost:8080',
        rewrite: path => path.replace(/^\/api\/aggregator/, ''),
      },
      '/api/tracker': {
        target: 'http://localhost:8081',
        rewrite: path => path.replace(/^\/api\/tracker/, ''),
      },
    },
  },
})
```

---

## Dockerfile: `frontend/Dockerfile`

```dockerfile
# Stage 1: build
FROM node:20-alpine AS builder
WORKDIR /app
COPY package*.json ./
RUN npm ci
COPY . .
RUN npm run build

# Stage 2: serve with nginx
FROM nginx:alpine
COPY --from=builder /app/dist /usr/share/nginx/html
COPY nginx.conf /etc/nginx/conf.d/default.conf
EXPOSE 80
```

`frontend/nginx.conf`:
```nginx
server {
    listen 80;
    root /usr/share/nginx/html;
    index index.html;

    # React Router — all routes serve index.html
    location / {
        try_files $uri $uri/ /index.html;
    }

    # Proxy API calls to backend services
    location /api/aggregator/ {
        proxy_pass http://aggregator:8080/;
    }
    location /api/tracker/ {
        proxy_pass http://tracker:8081/;
    }

    # Cache static assets with content hash
    location ~* \.(js|css|png|jpg|ico|woff2)$ {
        expires 1y;
        add_header Cache-Control "public, immutable";
    }
}
```

---

## Acceptance Criteria

- [ ] `npm run build` succeeds with no TypeScript errors
- [ ] Dashboard loads and shows APY chart with data from aggregator
- [ ] YieldComparator table shows current APYs with best protocol highlighted
- [ ] WalletTracker accepts address input and shows position
- [ ] MetaMask connect button works (or shows "MetaMask not installed" if not available)
- [ ] useSSE reconnects automatically on disconnect
- [ ] All number displays use JetBrains Mono font
- [ ] Dark theme consistent across all pages
- [ ] No console errors on page load
- [ ] Responsive: works on 1280px desktop minimum
