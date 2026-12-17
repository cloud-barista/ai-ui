import { useCallback, useEffect, useState } from 'react'
import { Navigate, Route, Routes, useLocation } from 'react-router-dom'
import Splash from './components/Splash'
import DashboardPage from './pages/DashboardPage'
import DeployPage from './pages/DeployPage'
import ServicePage from './pages/ServicePage'
import { AuthProvider } from './auth/AuthContext'
import RolesPage from './pages/rbac/RolesPage'
import RoleFormPage from './pages/rbac/RoleFormPage'
import RoleDetailPage from './pages/rbac/RoleDetailPage'
import UsersPage from './pages/rbac/UsersPage'
import AuditPage from './pages/rbac/AuditPage'

/** 화면 전환 시 스크롤을 맨 위로 되돌린다 (SPA 기본 동작은 스크롤 유지). */
function ScrollToTop() {
  const { pathname } = useLocation()
  useEffect(() => {
    window.scrollTo({ top: 0 })
  }, [pathname])
  return null
}

export default function App() {
  const { pathname } = useLocation()
  // 포털 첫 주소(/)로 들어왔을 때만 로딩 상자를 대시보드 위에 한 번 띄운다
  const [splash, setSplash] = useState(() => pathname === '/')
  const closeSplash = useCallback(() => setSplash(false), [])

  return (
    <AuthProvider>
      <ScrollToTop />
      <Routes>
        <Route path="/" element={<Navigate to="/dashboard" replace />} />
        <Route path="/dashboard" element={<DashboardPage />} />
        <Route path="/deploy" element={<DeployPage />} />
        <Route path="/services" element={<ServicePage />} />
        <Route path="/services/:id" element={<ServicePage />} />
        <Route path="/rbac" element={<Navigate to="/rbac/roles" replace />} />
        <Route path="/rbac/roles" element={<RolesPage />} />
        <Route path="/rbac/roles/new" element={<RoleFormPage />} />
        <Route path="/rbac/roles/:name" element={<RoleDetailPage />} />
        <Route path="/rbac/roles/:name/edit" element={<RoleFormPage />} />
        <Route path="/rbac/users" element={<UsersPage />} />
        <Route path="/rbac/audit" element={<AuditPage />} />
        <Route path="*" element={<Navigate to="/dashboard" replace />} />
      </Routes>
      {splash && <Splash onDone={closeSplash} />}
    </AuthProvider>
  )
}
