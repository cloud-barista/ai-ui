import type { Permission } from '../api/types'

/**
 * The permissions people tick in the role form, in words. The role form, the
 * role detail and the role list all describe a role with these, so a role
 * reads the same everywhere; the raw method and path stay available as detail.
 */
export interface PermissionGroup {
  id: string
  label: string
  hint: string
  perms: Permission[]
}

export const PERMISSION_GROUPS: PermissionGroup[] = [
  { id: 'infra-read', label: '인프라 조회', hint: '노드 · 스펙 · 연결 보기', perms: [{ method: 'GET', path: '/v1/infra/**' }] },
  {
    id: 'infra-write',
    label: '인프라 변경',
    hint: '노드 생성 · 제어 · 삭제 (실제 VM과 비용에 영향)',
    perms: [
      { method: 'POST', path: '/v1/infra/**' },
      { method: 'DELETE', path: '/v1/infra/**' },
    ],
  },
  { id: 'app-read', label: '앱 · 모델 조회', hint: '런타임 · 모델 · 배포 현황 보기', perms: [{ method: 'GET', path: '/v1/app/**' }] },
  {
    id: 'app-write',
    label: '앱 배포 · 삭제',
    hint: '추론 서비스와 앱 배포, 재배포, 삭제',
    perms: [
      { method: 'POST', path: '/v1/app/**' },
      { method: 'DELETE', path: '/v1/app/**' },
    ],
  },
]

/** Everything: the admin role. */
export const ALL_PERMISSIONS: PermissionGroup = {
  id: 'all',
  label: '모든 권한',
  hint: '모든 API 호출, 접근 관리(역할 · 사용자 · 감사 로그) 포함',
  perms: [{ method: '*', path: '/v1/**' }],
}

export const has = (list: Permission[], p: Permission) => list.some((x) => x.method === p.method && x.path === p.path)

export interface Described {
  /** The known groups the role has in full. */
  groups: PermissionGroup[]
  /** Permissions that belong to no known group (typed in by hand). */
  custom: Permission[]
}

export function describe(perms: Permission[]): Described {
  if (has(perms, ALL_PERMISSIONS.perms[0])) return { groups: [ALL_PERMISSIONS], custom: [] }
  const groups = PERMISSION_GROUPS.filter((g) => g.perms.every((p) => has(perms, p)))
  const covered = groups.flatMap((g) => g.perms)
  return { groups, custom: perms.filter((p) => !has(covered, p)) }
}
