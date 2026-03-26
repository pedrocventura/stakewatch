import { NavLink, Outlet } from 'react-router-dom'

export default function Layout() {
  return (
    <div className="min-h-screen bg-bg-primary text-slate-200">
      <nav className="border-b border-bg-tertiary px-6 py-4 flex items-center gap-8">
        <span className="font-mono font-bold text-accent text-lg tracking-tight">DeFi Analytics</span>
        <div className="flex gap-6 text-sm font-medium">
          {[['/', 'Dashboard'], ['/compare', 'Yield Compare'], ['/wallet', 'Wallet Tracker']].map(([to, label]) => (
            <NavLink key={to} to={to} end={to === '/'}
              className={({ isActive }) => isActive ? 'text-accent border-b-2 border-accent pb-1' : 'text-muted hover:text-slate-200 transition-colors'}>
              {label}
            </NavLink>
          ))}
        </div>
        <div className="ml-auto flex items-center gap-2 text-xs text-muted font-mono">
          <span className="w-2 h-2 rounded-full bg-accent animate-pulse-dot" />
          LIVE
        </div>
      </nav>
      <main className="p-6 max-w-7xl mx-auto">
        <Outlet />
      </main>
    </div>
  )
}
