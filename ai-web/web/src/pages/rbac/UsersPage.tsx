import { useState, type FormEvent } from 'react'
import AppShell from '../../components/AppShell'
import { api, errorText } from '../../api/client'
import { useLoad } from '../../api/useLoad'
import type { RbacUser } from '../../api/types'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { ErrorBox, Panel, RequireRbac } from './common'

const PAGE = 20

export default function UsersPage() {
  const [search, setSearch] = useState('')
  const [applied, setApplied] = useState('')
  const [first, setFirst] = useState(0)
  const users = useLoad(() => api.rbacUsers({ search: applied, first, max: PAGE }), [applied, first])
  const roles = useLoad(async () => (await api.roles()).data, [])

  const [target, setTarget] = useState<RbacUser | null>(null)
  const [chosen, setChosen] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [dialogError, setDialogError] = useState<string | null>(null)
  const [done, setDone] = useState<string | null>(null)

  function open(u: RbacUser) {
    setTarget(u)
    setChosen(u.roles)
    setDialogError(null)
  }

  async function save() {
    if (!target) return
    setBusy(true)
    setDialogError(null)
    try {
      await api.setUserRoles(target.id, chosen)
      setDone(`${target.username}의 역할을 저장했습니다. 다음 로그인(또는 토큰 갱신)부터 적용됩니다.`)
      setTarget(null)
      users.reload()
    } catch (e) {
      setDialogError(errorText(e))
    } finally {
      setBusy(false)
    }
  }

  function submitSearch(e: FormEvent) {
    e.preventDefault()
    setFirst(0)
    setApplied(search.trim())
  }

  const list = users.data?.data ?? []
  const hasNext = users.data?.meta.hasNext === true

  return (
    <RequireRbac>
      <AppShell crumb={['접근 관리', '사용자 · 역할 배정']} title="사용자 · 역할 배정" subtitle="사용자에게 역할을 주거나 뺍니다. 사용자 계정 자체는 Keycloak에서 만듭니다.">
        <Panel>
          <form onSubmit={submitSearch} className="mb-3 flex max-w-md gap-2">
            <Input value={search} onChange={(e) => setSearch(e.target.value)} placeholder="사용자 이름 · 이메일 검색" aria-label="사용자 검색" />
            <Button type="submit" variant="outline">
              검색
            </Button>
          </form>
          {done && (
            <p role="status" className="mb-3 rounded-md border border-line bg-wash px-3 py-2 text-[13px]">
              {done}
            </p>
          )}
          {users.error && <ErrorBox>{users.error}</ErrorBox>}
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>사용자</TableHead>
                <TableHead>이메일</TableHead>
                <TableHead>역할</TableHead>
                <TableHead className="text-right">작업</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {users.loading && (
                <TableRow>
                  <TableCell colSpan={4} className="text-muted-ink">
                    불러오는 중…
                  </TableCell>
                </TableRow>
              )}
              {!users.loading && list.length === 0 && (
                <TableRow>
                  <TableCell colSpan={4} className="text-muted-ink">
                    사용자가 없습니다.
                  </TableCell>
                </TableRow>
              )}
              {list.map((u) => (
                <TableRow key={u.id}>
                  <TableCell className="font-medium">
                    {u.username} {!u.enabled && <Badge variant="outline">비활성</Badge>}
                  </TableCell>
                  <TableCell className="text-muted-ink">{u.email || '—'}</TableCell>
                  <TableCell>
                    <div className="flex flex-wrap gap-1">
                      {u.roles.length === 0 ? <span className="text-muted-ink">없음</span> : u.roles.map((r) => <Badge key={r}>{r}</Badge>)}
                    </div>
                  </TableCell>
                  <TableCell className="text-right">
                    <Button variant="outline" size="sm" onClick={() => open(u)}>
                      역할 변경
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          <div className="mt-3 flex items-center gap-2">
            <Button variant="outline" size="sm" disabled={first === 0} onClick={() => setFirst(Math.max(0, first - PAGE))}>
              이전
            </Button>
            <span className="text-xs text-muted-ink">
              {list.length > 0 ? `${first + 1}–${first + list.length}` : '—'}
            </span>
            <Button variant="outline" size="sm" disabled={!hasNext} onClick={() => setFirst(first + PAGE)}>
              다음
            </Button>
          </div>
        </Panel>

        <Dialog open={target !== null} onOpenChange={(o) => !o && setTarget(null)}>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>{target?.username}의 역할</DialogTitle>
              <DialogDescription>선택한 역할만 남고 나머지는 빠집니다.</DialogDescription>
            </DialogHeader>
            {dialogError && <ErrorBox>{dialogError}</ErrorBox>}
            <div className="grid gap-2">
              {roles.data?.map((r) => (
                <label key={r.name} className="flex cursor-pointer items-start gap-2.5">
                  <Checkbox
                    checked={chosen.includes(r.name)}
                    onCheckedChange={(v) => setChosen((cur) => (v === true ? [...cur, r.name] : cur.filter((x) => x !== r.name)))}
                    className="mt-0.5"
                  />
                  <span>
                    <span className="block font-medium">{r.name}</span>
                    {r.description && <span className="block text-xs text-muted-ink">{r.description}</span>}
                  </span>
                </label>
              ))}
            </div>
            <DialogFooter>
              <Button variant="outline" onClick={() => setTarget(null)} disabled={busy}>
                취소
              </Button>
              <Button onClick={() => void save()} disabled={busy}>
                저장
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </AppShell>
    </RequireRbac>
  )
}
