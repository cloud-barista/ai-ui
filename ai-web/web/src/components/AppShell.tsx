import type { ReactNode } from 'react'
import { NavLink } from 'react-router-dom'
import Logo from './Logo'
import { nowMinute } from '../lib/rules'
import { api } from '../api/client'
import { usePoll } from '../api/usePoll'
import { SourceLegend } from './Source'
import { useAuth } from '../auth/AuthContext'

const ICON = {
  dashboard: (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <rect x="3" y="3" width="7" height="9" rx="1.5" />
      <rect x="14" y="3" width="7" height="5" rx="1.5" />
      <rect x="14" y="12" width="7" height="9" rx="1.5" />
      <rect x="3" y="16" width="7" height="5" rx="1.5" />
    </svg>
  ),
  deploy: (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M12 17V9" />
      <path d="M8.5 12.5 12 9l3.5 3.5" />
      <path d="M7 18H6.5a4.5 4.5 0 0 1-.6-8.96A6 6 0 0 1 17.6 8.5 4.5 4.5 0 0 1 17.5 18H17" />
    </svg>
  ),
  service: (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M12 3v8" />
      <path d="M6.4 6.4a8 8 0 1 0 11.2 0" />
    </svg>
  ),
}

// Each entry shows only for a user whose roles allow the AI-API call in need.
const NAV = [
  { to: '/dashboard', label: '대시보드', icon: ICON.dashboard, need: ['GET', '/v1/infra/nodes'] },
  { to: '/deploy', label: 'AI 서비스 배포', icon: ICON.deploy, need: ['POST', '/v1/app/deployments'] },
  { to: '/services', label: '서비스 운영 · 기동', icon: ICON.service, need: ['GET', '/v1/app/deployments'] },
] as const

const ACCESS_NAV = [
  { to: '/rbac/roles', label: '역할 · 권한' },
  { to: '/rbac/users', label: '사용자 · 역할 배정' },
  { to: '/rbac/audit', label: '감사 로그' },
]

interface Props {
  crumb: string[]
  title: string
  subtitle?: string
  actions?: ReactNode
  showTime?: boolean
  children: ReactNode
}

export default function AppShell({ crumb, title, subtitle, actions, showTime, children }: Props) {
  const { me, can, logout } = useAuth()
  const status = usePoll(async () => (await api.status()).data, 30000)
  const ns = status.data?.namespace ?? '—'
  // Mock data either way: the BFF alone, or AI-API serving saved responses.
  const mode = status.data?.mode === 'mock' || status.data?.aiApi?.mode === 'mock' ? 'mock' : status.data?.mode
  return (
    <div className="shell">
      <nav className="nav-side" aria-label="주 메뉴">
        <div className="brand">
          <Logo size={40} />
          <div className="brand-text">
            <span className="brand-name">AI-MCMP</span>
            <span className="brand-sub">Web Portal</span>
          </div>
        </div>
        <div className="nav-group">
          <span className="nav-label">AI 서비스 인프라</span>
          {NAV.filter((n) => can(n.need[0], n.need[1])).map((n) => (
            <NavLink key={n.to} to={n.to} className={({ isActive }) => `nav${isActive ? ' nav-on' : ''}`}>
              {n.icon}
              {n.label}
            </NavLink>
          ))}
        </div>
        {can('GET', '/v1/rbac/roles') && (
          <div className="nav-group">
            <span className="nav-label">접근 관리</span>
            {ACCESS_NAV.map((n) => (
              <NavLink key={n.to} to={n.to} className={({ isActive }) => `nav${isActive ? ' nav-on' : ''}`}>
                {n.label}
              </NavLink>
            ))}
          </div>
        )}
      </nav>
      <main className="main">
        <div className="topbar">
          <div className="crumb">
            {crumb.map((c, i) => (
              <span key={`${c}-${i}`}>
                {i > 0 && (
                  <span className="sep" aria-hidden="true">
                    /
                  </span>
                )}
                {i === crumb.length - 1 ? <b>{c}</b> : c}
              </span>
            ))}
          </div>
          <div className="pills">
            {mode === 'mock' && (
              <span className="pill pill-mock" title="통합 VM에서 받아 둔 응답으로 동작합니다. 배포 · 제어는 시뮬레이션입니다">
                목 데이터
              </span>
            )}
            {status.error && <span className="pill pill-mock">백엔드 연결 안 됨</span>}
            {status.data?.aiApiError && <span className="pill pill-mock">AI-API 연결 안 됨</span>}
            {status.data?.aiApi?.mode === 'live' && !status.data.aiApi.actions && (
              <span className="pill" title="AI-API가 실제 프레임워크를 조회만 합니다. 배포 · 제어는 AIAPI_MODE=live-write일 때만 나갑니다">
                조회 전용
              </span>
            )}
            {status.data?.aiApp?.dryRun && <span className="pill pill-mock">AI-App dry-run</span>}
            <span className="pill">
              Namespace <b className="mono">{ns}</b>
            </span>
            {showTime && <span className="pill">{nowMinute()} 기준</span>}
            {me && (
              <>
                <span className="pill pill-strong" title={me.roles.join(', ') || '역할 없음'}>
                  {me.username}
                  {me.roles.length > 0 && <span style={{ fontWeight: 400 }}> · {me.roles.join(', ')}</span>}
                </span>
                <button className="btn btn-sm" onClick={() => void logout()}>
                  로그아웃
                </button>
              </>
            )}
          </div>
        </div>
        <div className="page-head">
          <div>
            <h1>{title}</h1>
            {subtitle && <p>{subtitle}</p>}
          </div>
          {actions && <div className="actions">{actions}</div>}
        </div>
        {children}
      </main>
      {mode === 'mock' && <SourceLegend />}
    </div>
  )
}
