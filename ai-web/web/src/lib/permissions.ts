import type { Permission } from '../api/types'

/** Same rule as AI-API: "*" is one path segment, a last "**" is the rest. */
export function matchPath(pattern: string, path: string): boolean {
  const ps = pattern.split('/')
  const xs = path.split('/')
  for (let i = 0; i < ps.length; i++) {
    if (ps[i] === '**') return true
    if (i >= xs.length || (ps[i] !== '*' && ps[i] !== xs[i])) return false
  }
  return ps.length === xs.length
}

export function allows(perms: Permission[], method: string, path: string): boolean {
  return perms.some((p) => (p.method === '*' || p.method === method) && matchPath(p.path, path))
}
