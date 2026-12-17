import { Link, useParams } from 'react-router-dom'
import AppShell from '../../components/AppShell'
import { api } from '../../api/client'
import { useLoad } from '../../api/useLoad'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { ErrorBox, Panel, RequireRbac } from './common'

export default function RoleDetailPage() {
  const { name = '' } = useParams()
  const role = useLoad(async () => (await api.role(name)).data, [name])
  const r = role.data

  return (
    <RequireRbac>
      <AppShell
        crumb={['접근 관리', '역할 · 권한', name]}
        title={`역할 · ${name}`}
        subtitle={r?.description || undefined}
        actions={
          r && !r.protected ? (
            <Button asChild>
              <Link to={`/rbac/roles/${encodeURIComponent(name)}/edit`}>수정</Link>
            </Button>
          ) : undefined
        }
      >
        <Panel>
          {role.error && <ErrorBox>{role.error}</ErrorBox>}
          {role.loading && <p className="text-muted-ink">불러오는 중…</p>}
          {r && (
            <>
              <p className="mb-3 flex items-center gap-2">
                <b>{r.name}</b>
                {r.protected && <Badge variant="outline">변경 · 삭제 불가</Badge>}
                <span className="text-muted-ink">권한 {r.permissionCount}개</span>
              </p>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>메서드</TableHead>
                    <TableHead>경로</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {(r.permissions ?? []).length === 0 && (
                    <TableRow>
                      <TableCell colSpan={2} className="text-muted-ink">
                        이 역할에는 호출할 수 있는 API가 없습니다.
                      </TableCell>
                    </TableRow>
                  )}
                  {(r.permissions ?? []).map((p, i) => (
                    <TableRow key={i}>
                      <TableCell className="font-mono">{p.method}</TableCell>
                      <TableCell className="font-mono">{p.path}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </>
          )}
          <p className="mt-4">
            <Link to="/rbac/roles">← 역할 목록</Link>
          </p>
        </Panel>
      </AppShell>
    </RequireRbac>
  )
}
