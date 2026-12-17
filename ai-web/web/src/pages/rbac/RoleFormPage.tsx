import { useEffect, useState, type FormEvent } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import AppShell from '../../components/AppShell'
import { api, errorText } from '../../api/client'
import { useLoad } from '../../api/useLoad'
import type { Permission } from '../../api/types'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input, Textarea } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ErrorBox, Panel, RequireRbac } from './common'

/** The common permissions, so that most roles are made by ticking boxes. */
const PRESETS: { id: string; label: string; hint: string; perms: Permission[] }[] = [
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

const has = (list: Permission[], p: Permission) => list.some((x) => x.method === p.method && x.path === p.path)
const presetPerms = PRESETS.flatMap((p) => p.perms)

export default function RoleFormPage() {
  const { name: editing } = useParams()
  const navigate = useNavigate()
  const existing = useLoad(async () => (editing ? (await api.role(editing)).data : null), [editing])

  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [perms, setPerms] = useState<Permission[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (existing.data) {
      setName(existing.data.name)
      setDescription(existing.data.description)
      setPerms(existing.data.permissions ?? [])
    }
  }, [existing.data])

  const custom = perms.filter((p) => !has(presetPerms, p))
  const presetOn = (id: string) => PRESETS.find((p) => p.id === id)!.perms.every((p) => has(perms, p))
  function togglePreset(id: string, on: boolean) {
    const target = PRESETS.find((p) => p.id === id)!.perms
    setPerms((cur) => (on ? [...cur, ...target.filter((p) => !has(cur, p))] : cur.filter((p) => !has(target, p))))
  }
  function setCustom(i: number, patch: Partial<Permission>) {
    const row = custom[i]
    setPerms((cur) => cur.map((p) => (p === row ? { ...p, ...patch } : p)))
  }

  async function save(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      if (editing) await api.updateRole(editing, { description, permissions: perms })
      else await api.createRole({ name: name.trim(), description, permissions: perms })
      navigate(`/rbac/roles/${encodeURIComponent(editing ?? name.trim())}`)
    } catch (err) {
      setError(errorText(err))
      setBusy(false)
    }
  }

  const title = editing ? `역할 수정 · ${editing}` : '역할 추가'
  return (
    <RequireRbac>
      <AppShell crumb={['접근 관리', '역할 · 권한', editing ? '수정' : '추가']} title={title} subtitle="역할 이름과 이 역할이 호출할 수 있는 API를 정합니다.">
        <Panel>
          {(error ?? existing.error) && <ErrorBox>{error ?? existing.error}</ErrorBox>}
          <form onSubmit={(e) => void save(e)} className="grid max-w-2xl gap-5">
            <div className="grid gap-1.5">
              <Label htmlFor="role-name">역할 이름</Label>
              <Input
                id="role-name"
                value={name}
                onChange={(e) => setName(e.target.value)}
                disabled={!!editing}
                required
                maxLength={64}
                pattern="[^\s/\\]+"
                title="공백과 슬래시 없이 64자까지"
                placeholder="예: auditor"
              />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="role-desc">설명</Label>
              <Textarea id="role-desc" value={description} onChange={(e) => setDescription(e.target.value)} maxLength={300} />
            </div>

            <fieldset className="m-0 grid min-w-0 gap-2 border-0 p-0">
              <legend className="mb-1 text-xs font-medium text-ink">권한</legend>
              {PRESETS.map((p) => (
                <label key={p.id} className="flex cursor-pointer items-start gap-2.5 rounded-md border border-line p-2.5 hover:bg-wash/60">
                  <Checkbox checked={presetOn(p.id)} onCheckedChange={(v) => togglePreset(p.id, v === true)} className="mt-0.5" />
                  <span>
                    <span className="block font-medium">{p.label}</span>
                    <span className="block text-xs text-muted-ink">
                      {p.hint} · <span className="font-mono">{p.perms.map((x) => `${x.method} ${x.path}`).join(', ')}</span>
                    </span>
                  </span>
                </label>
              ))}
            </fieldset>

            <div className="grid gap-2">
              <Label>직접 입력한 권한</Label>
              <p className="text-xs text-muted-ink">
                메서드는 대문자 HTTP 메서드나 <span className="font-mono">*</span>, 경로는 <span className="font-mono">/v1/</span>로 시작합니다.{' '}
                <span className="font-mono">*</span>는 경로 한 마디, 끝의 <span className="font-mono">**</span>는 나머지 전체입니다.
              </p>
              {custom.map((p, i) => (
                <div key={i} className="flex gap-2">
                  <Input value={p.method} onChange={(e) => setCustom(i, { method: e.target.value })} className="w-28 font-mono" aria-label="메서드" />
                  <Input value={p.path} onChange={(e) => setCustom(i, { path: e.target.value })} className="font-mono" aria-label="경로" />
                  <Button type="button" variant="outline" onClick={() => setPerms((cur) => cur.filter((x) => x !== p))}>
                    삭제
                  </Button>
                </div>
              ))}
              <div>
                <Button type="button" variant="outline" size="sm" onClick={() => setPerms((cur) => [...cur, { method: 'GET', path: '/v1/' }])}>
                  권한 줄 추가
                </Button>
              </div>
            </div>

            <div className="flex gap-2">
              <Button type="submit" disabled={busy || existing.loading}>
                {editing ? '저장' : '역할 만들기'}
              </Button>
              <Button asChild variant="outline">
                <Link to="/rbac/roles">취소</Link>
              </Button>
            </div>
          </form>
        </Panel>
      </AppShell>
    </RequireRbac>
  )
}
