import type { ReactNode } from 'react'
import { Navigate } from 'react-router-dom'
import { useAuth } from '../../auth/AuthContext'

/** The panel every access-management screen puts its content in. */
export function Panel({ children }: { children: ReactNode }) {
  return <div className="rounded-lg border border-line bg-white p-4">{children}</div>
}

export function ErrorBox({ children }: { children: ReactNode }) {
  return (
    <div role="alert" className="mb-3 rounded-md border border-red-200 bg-danger-wash px-3 py-2 text-[13px] text-danger">
      {children}
    </div>
  )
}

/** Sends a user whose roles do not allow the screen back to the dashboard. */
export function RequireRbac({ children }: { children: ReactNode }) {
  const { can } = useAuth()
  return can('GET', '/v1/rbac/roles') ? children : <Navigate to="/dashboard" replace />
}
