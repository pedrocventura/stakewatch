const COLORS: Record<string, string> = {
  etherfi: 'text-accent border-accent/30 bg-accent/10',
  lido: 'text-blue-400 border-blue-400/30 bg-blue-400/10',
  rocketpool: 'text-orange-400 border-orange-400/30 bg-orange-400/10',
}
export default function ProtocolBadge({ protocol }: { protocol: string }) {
  const NAMES: Record<string, string> = { etherfi: 'Ether.fi', lido: 'Lido', rocketpool: 'Rocket Pool' }
  return (
    <span className={`inline-flex items-center px-2 py-0.5 rounded border text-xs font-mono font-medium ${COLORS[protocol] ?? 'text-slate-400 border-slate-600'}`}>
      {NAMES[protocol] ?? protocol}
    </span>
  )
}
