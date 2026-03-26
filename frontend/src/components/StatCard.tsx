interface StatCardProps {
  label: string; value: string; unit?: string; sub?: string
  highlight?: boolean; mono?: boolean
}
export default function StatCard({ label, value, unit, sub, highlight, mono }: StatCardProps) {
  return (
    <div className="bg-bg-secondary border border-bg-tertiary rounded-lg p-5">
      <p className="text-muted text-xs font-medium uppercase tracking-wider mb-2">{label}</p>
      <div className="flex items-baseline gap-1">
        <span className={`text-3xl font-bold ${highlight ? 'text-accent' : 'text-slate-100'} ${mono ? 'font-mono' : ''}`}>
          {value}
        </span>
        {unit && <span className="text-muted text-sm font-mono">{unit}</span>}
      </div>
      {sub && <p className="text-muted text-xs mt-1">{sub}</p>}
    </div>
  )
}
