import { useState } from 'react'
import { Link } from 'react-router-dom'
import AppShell from '../../components/AppShell'
import { api, errorText } from '../../api/client'
import { useLoad } from '../../api/useLoad'
import type { Role } from '../../api/types'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { describe } from '@/lib/permissionGroups'
import { ErrorBox, Panel, RequireRbac } from './common'

export default function RolesPage() {
  const roles = useLoad(async () => (await api.roles()).data, [])
  const [target, setTarget] = useState<Role | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function remove() {
    if (!target) return
    setBusy(true)
    try {
      await api.deleteRole(target.name)
      setTarget(null)
      roles.reload()
    } catch (e) {
      setError(errorText(e))
      setTarget(null)
    } finally {
      setBusy(false)
    }
  }

  return (
    <RequireRbac>
      <AppShell
        crumb={['접근 관리', '역할 · 권한']}
        title="역할 · 권한"
        subtitle="역할마다 호출할 수 있는 API(경로와 메서드)를 정합니다. 사용자에게 역할을 주면 그 권한이 적용됩니다."
        actions={
          <Button asChild>
            <Link to="/rbac/roles/new">역할 추가</Link>
          </Button>
        }
      >
        <Panel>
          {(error ?? roles.error) && <ErrorBox>{error ?? roles.error}</ErrorBox>}
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>역할</TableHead>
                <TableHead>설명</TableHead>
                <TableHead>권한</TableHead>
                <TableHead className="text-right">작업</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {roles.loading && (
                <TableRow>
                  <TableCell colSpan={4} className="text-muted-ink">
                    불러오는 중…
                  </TableCell>
                </TableRow>
              )}
              {roles.data?.map((r) => (
                <TableRow key={r.name}>
                  <TableCell>
                    <Link to={`/rbac/roles/${encodeURIComponent(r.name)}`} className="font-medium">
                      {r.name}
                    </Link>{' '}
                    {r.protected && <Badge variant="outline">변경 불가</Badge>}
                  </TableCell>
                  <TableCell className="text-muted-ink">{r.description || '—'}</TableCell>
                  <TableCell>
                    <RoleSummary role={r} />
                  </TableCell>
                  <TableCell className="text-right">
                    <div className="flex justify-end gap-2">
                      <Button asChild variant="outline" size="sm">
                        <Link to={`/rbac/roles/${encodeURIComponent(r.name)}`}>상세</Link>
                      </Button>
                      <Button asChild variant="outline" size="sm" className={r.protected ? 'pointer-events-none opacity-50' : ''}>
                        <Link to={`/rbac/roles/${encodeURIComponent(r.name)}/edit`} aria-disabled={r.protected} tabIndex={r.protected ? -1 : 0}>
                          수정
                        </Link>
                      </Button>
                      <Button variant="destructive" size="sm" disabled={r.protected} onClick={() => setTarget(r)}>
                        삭제
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Panel>

        <Dialog open={target !== null} onOpenChange={(o) => !o && setTarget(null)}>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>역할을 삭제할까요?</DialogTitle>
              <DialogDescription>
                <b>{target?.name}</b> 역할을 삭제하면 이 역할을 가진 모든 사용자에게서도 빠지고, 되돌릴 수 없습니다.
              </DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <Button variant="outline" onClick={() => setTarget(null)} disabled={busy}>
                취소
              </Button>
              <Button variant="destructive" onClick={() => void remove()} disabled={busy}>
                삭제
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </AppShell>
    </RequireRbac>
  )
}

/** The role's permissions in words, as in the role form. */
function RoleSummary({ role }: { role: Role }) {
  const d = describe(role.permissions ?? [])
  if (d.groups.length === 0 && d.custom.length === 0) return <span className="text-muted-ink">없음</span>
  return (
    <div className="flex flex-wrap gap-1">
      {d.groups.map((g) => (
        <Badge key={g.id} title={g.hint}>
          {g.label}
        </Badge>
      ))}
      {d.custom.length > 0 && <Badge variant="outline">직접 입력 {d.custom.length}</Badge>}
    </div>
  )
}
