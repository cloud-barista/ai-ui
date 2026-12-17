import { Link, useParams } from 'react-router-dom'
import AppShell from '../../components/AppShell'
import { api } from '../../api/client'
import { useLoad } from '../../api/useLoad'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { describe } from '@/lib/permissionGroups'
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
                
              </p>
              {(() => {
                const d = describe(r.permissions ?? [])
                return (
                  <section className="mb-5">
                    <h2 className="mb-2 text-sm font-semibold">이 역할로 할 수 있는 일</h2>
                    {d.groups.length === 0 && d.custom.length === 0 && <p className="text-muted-ink">호출할 수 있는 API가 없습니다.</p>}
                    <ul className="grid list-none gap-2 p-0">
                      {d.groups.map((g) => (
                        <li key={g.id} className="rounded-md border border-line p-2.5">
                          <span className="block font-medium">{g.label}</span>
                          <span className="block text-xs text-muted-ink">{g.hint}</span>
                        </li>
                      ))}
                      {d.custom.length > 0 && (
                        <li className="rounded-md border border-line p-2.5">
                          <span className="block font-medium">직접 입력한 권한 {d.custom.length}개</span>
                          <span className="block text-xs text-muted-ink">아래 상세 API에서 확인하세요.</span>
                        </li>
                      )}
                    </ul>
                  </section>
                )
              })()}
              <section>
                <h2 className="mb-1 text-sm font-semibold">상세 API</h2>
                <p className="mb-2 text-xs text-muted-ink">
                  위 항목이 실제로 허용하는 API입니다. <span className="font-mono">*</span>는 경로 한 마디, 끝의 <span className="font-mono">**</span>는 그 아래 전부입니다.
                </p>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>메서드</TableHead>
                      <TableHead>경로</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {(r.permissions ?? []).map((p, i) => (
                      <TableRow key={i}>
                        <TableCell className="font-mono">{p.method}</TableCell>
                        <TableCell className="font-mono">{p.path}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </section>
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
