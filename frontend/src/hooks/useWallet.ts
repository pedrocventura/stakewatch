import { useState, useCallback } from 'react'
import { BrowserProvider } from 'ethers'

interface WalletState { address: string | null; connected: boolean; connecting: boolean; error: string | null }

interface EthereumProvider {
  request: (args: { method: string; params?: unknown[] | Record<string, unknown> }) => Promise<unknown>
}

export function useWallet() {
  const [state, setState] = useState<WalletState>({ address: null, connected: false, connecting: false, error: null })

  const connect = useCallback(async () => {
    if (!window.ethereum) { setState(s => ({ ...s, error: 'MetaMask not installed' })); return }
    setState(s => ({ ...s, connecting: true, error: null }))
    try {
      const provider = new BrowserProvider(window.ethereum as EthereumProvider)
      const accounts = await provider.send('eth_requestAccounts', []) as string[]
      setState({ address: accounts[0], connected: true, connecting: false, error: null })
    } catch (err) {
      setState(s => ({ ...s, connecting: false, error: err instanceof Error ? err.message : 'Connection failed' }))
    }
  }, [])

  const disconnect = useCallback(() => {
    setState({ address: null, connected: false, connecting: false, error: null })
  }, [])

  return { ...state, connect, disconnect }
}
