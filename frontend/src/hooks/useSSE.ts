import { useEffect, useRef, useState } from 'react'

interface UseSSEOptions<T> {
  url: string; enabled?: boolean; onMessage?: (event: T) => void
}

export function useSSE<T>({ url, enabled = true, onMessage }: UseSSEOptions<T>) {
  const [connected, setConnected] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const esRef = useRef<EventSource | null>(null)

  useEffect(() => {
    if (!enabled) return
    const es = new EventSource(url)
    esRef.current = es
    es.addEventListener('connected', () => { setConnected(true); setError(null) })
    es.addEventListener('event', (e: MessageEvent) => {
      try { onMessage?.(JSON.parse(e.data as string) as T) } catch { /* ignore */ }
    })
    es.onerror = () => { setConnected(false); setError('Connection lost, reconnecting...') }
    return () => { es.close(); esRef.current = null }
  }, [url, enabled]) // eslint-disable-line react-hooks/exhaustive-deps

  return { connected, error }
}
