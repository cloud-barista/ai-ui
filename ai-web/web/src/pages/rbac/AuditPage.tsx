import { useState } from 'react'
import AppShell from '../../components/AppShell'
import { api } from '../../api/client'
import { useLoad } from '../../api/useLoad'
import { Button } from '@/components/ui/button'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { ErrorBox, Panel, RequireRbac } from './common'

const PAGE = 50

export default function AuditPage() {
  const [kind, setKind] = useState<'admin' | 'login'>('admin')
  const [first, setFirst] = useState(0)
  const events = useLoad(() => api.audit({ kind, first, max: PAGE }), [kind, first])
  const list = events.data?.data ?? []

  function pick(k: 'admin' | 'login') {
    setKind(k)
    setFirst(0)
  }

  return (
    <RequireRbac>
      <AppShell crumb={['접근 관리', '감사 로그']} title="감사 로그" subtitle="Keycloak이 기록한 변경 내역과 로그인 이벤트입니다. 최신순입니다.">
        <Panel>
          <div className="mb-3 flex gap-2" role="group" aria-label="로그 종류">
            <Button variant={kind === 'admin' ? 'default' : 'outline'} size="sm" onClick={() => pick('admin')}>
              변경 내역
            </Button>
            <Button variant={kind === 'login' ? 'default' : 'outline'} size="sm" onClick={() => pick('login')}>
              로그인
            </Button>
          </div>
          {events.error && <ErrorBox>{events.error}</ErrorBox>}
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>시각</TableHead>
                <TableHead>유형</TableHead>
                <TableHead>대상</TableHead>
                <TableHead>사용자 ID</TableHead>
                <TableHead>IP</TableHead>
                <TableHead>오류</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {events.loading && (
                <TableRow>
                  <TableCell colSpan={6} className="text-muted-ink">
                    불러오는 중…
                  </TableCell>
                </TableRow>
              )}
              {!events.loading && list.length === 0 && (
                <TableRow>
                  <TableCell colSpan={6} className="text-muted-ink">
                    기록이 없습니다.
                  </TableCell>
                </TableRow>
              )}
              {list.map((e, i) => (
                <TableRow key={`${e.time}-${i}`}>
                  <TableCell className="whitespace-nowrap">{new Date(e.time).toLocaleString('ko-KR')}</TableCell>
                  <TableCell className="font-mono">{e.type}</TableCell>
                  <TableCell className="font-mono text-xs">{e.resource || '—'}</TableCell>
                  <TableCell className="font-mono text-xs">{e.userId || '—'}</TableCell>
                  <TableCell className="font-mono text-xs">{e.ipAddress || '—'}</TableCell>
                  <TableCell className="text-danger">{e.error || ''}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          <div className="mt-3 flex items-center gap-2">
            <Button variant="outline" size="sm" disabled={first === 0} onClick={() => setFirst(Math.max(0, first - PAGE))}>
              이전
            </Button>
            <span className="text-xs text-muted-ink">{list.length > 0 ? `${first + 1}–${first + list.length}` : '—'}</span>
            <Button variant="outline" size="sm" disabled={events.data?.meta.hasNext !== true} onClick={() => setFirst(first + PAGE)}>
              다음
            </Button>
          </div>
        </Panel>
      </AppShell>
    </RequireRbac>
  )
}
