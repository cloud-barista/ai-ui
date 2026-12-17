import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { api, BffError, errorText, logout as endSession } from '../api/client'
import type { Me } from '../api/types'
import { allows } from '../lib/permissions'

type State = { status: 'loading' } | { status: 'off' } | { status: 'in'; me: Me } | { status: 'error'; message: string }

interface Auth {
  /** The signed-in user; null when sign-in is off. */
  me: Me | null
  /** Whether the user may call this AI-API route. Always true when sign-in is off. */
  can: (method: string, path: string) => boolean
  logout: () => Promise<void>
}

const Ctx = createContext<Auth | null>(null)

export function useAuth(): Auth {
  const v = useContext(Ctx)
  if (!v) throw new Error('useAuth needs AuthProvider')
  return v
}

/** Finds out who is signed in before the screens show. A user who is not signed in is sent to Keycloak. */
export function AuthProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<State>({ status: 'loading' })

  const load = useCallback(() => {
    setState({ status: 'loading' })
    api
      .me()
      .then((r) => setState({ status: 'in', me: r.data }))
      .catch((e: unknown) => {
        // 401 is already on its way to Keycloak. 404: AI-API has no sign-in.
        if (e instanceof BffError && e.status === 401) return
        if (e instanceof BffError && (e.status === 404 || e.code === 'NOT_ENABLED')) setState({ status: 'off' })
        else setState({ status: 'error', message: errorText(e) })
      })
  }, [])

  useEffect(load, [load])

  const value = useMemo<Auth | null>(() => {
    if (state.status !== 'in' && state.status !== 'off') return null
    const me = state.status === 'in' ? state.me : null
    return {
      me,
      can: (method, path) => (me ? allows(me.permissions, method, path) : true),
      logout: async () => {
        window.location.assign(await endSession())
      },
    }
  }, [state])

  if (value) return <Ctx.Provider value={value}>{children}</Ctx.Provider>
  if (state.status === 'error') {
    return (
      <div style={{ padding: 40 }}>
        <p>로그인 상태를 확인하지 못했습니다: {state.message}</p>
        <button className="btn" onClick={load}>
          다시 시도
        </button>
      </div>
    )
  }
  return <div style={{ padding: 40, color: 'var(--muted)' }}>로그인 확인 중…</div>
}
