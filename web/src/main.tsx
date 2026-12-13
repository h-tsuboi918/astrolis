import { useEffect, useMemo, useState } from 'react'
import { createRoot } from 'react-dom/client'
import '@xyflow/react/dist/style.css'
import './styles.css'
import { createApi, errorText } from './api'
import { createDemoApi } from './demo'
import type { Identity, Snapshot, Workspace } from './contracts'
import { Dialog } from './Dialogs'
import { Explorer } from './Explorer'

const demoApi = import.meta.env.VITE_DEMO_MODE === "true" ? createDemoApi() : undefined
const initialApi = demoApi ?? createApi()

function App({ onReset }: { onReset: () => void }) {
  const [identity, setIdentity] = useState<Identity>()
  const [workspaces, setWorkspaces] = useState<Workspace[]>()
  const [workspaceId, setWorkspaceId] = useState('')
  const [snapshots, setSnapshots] = useState<Snapshot[]>()
  const [snapshotId, setSnapshotId] = useState('')
  const [error, setError] = useState('')
  const [snapshotDialog, setSnapshotDialog] = useState(false)
  const [name, setName] = useState('')
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState('')
  const api = useMemo(() => demoApi ?? createApi(identity?.csrfToken), [identity?.csrfToken])
  const active = snapshots?.find(item => item.id === snapshotId)
  const snapshotApi = useMemo(() => api.snapshot(workspaceId, snapshotId), [api, workspaceId, snapshotId])

  useEffect(() => {
    let active = true
    void Promise.all([initialApi.identity(), initialApi.workspaces()]).then(([me, rows]) => {
      if (!active) return
      setIdentity(me); setWorkspaces(rows); setWorkspaceId(rows[0]?.id ?? '')
    }).catch(cause => { if (active) setError(errorText(cause)) })
    return () => { active = false }
  }, [])

  useEffect(() => {
    if (!workspaceId) return
    const controller = new AbortController()
    void api.snapshots(workspaceId, controller.signal).then(rows => {
      if (controller.signal.aborted) return
      setSnapshots(rows)
      setSnapshotId((rows.find(item => item.kind === 'working') ?? rows[0])?.id ?? '')
    }).catch(cause => { if (!controller.signal.aborted) setError(errorText(cause)) })
    return () => controller.abort()
  }, [api, workspaceId])

  return <div className="app-shell">
    <header className="app-header">
      <h1><span className="brand-mark" aria-hidden="true">✧</span> Astrolis</h1>
      <div className="header-selectors">
        <label>ワークスペース<select disabled={!workspaces?.length} value={workspaceId} onChange={event => {
          setWorkspaceId(event.target.value); setSnapshots(undefined); setSnapshotId(''); setError('')
        }}>
          {!workspaces?.length && <option value="">未選択</option>}
          {workspaces?.map(workspace => <option key={workspace.id} value={workspace.id}>{workspace.name}</option>)}
        </select></label>
        <label>スナップショット<select disabled={!snapshots?.length} value={snapshotId} onChange={event => setSnapshotId(event.target.value)}>
          {!snapshots?.length && <option value="">未選択</option>}
          {snapshots?.map(snapshot => <option key={snapshot.id} value={snapshot.id}>{snapshot.name}</option>)}
        </select></label>
      </div>
      <div className="session">{identity?.displayName && <span>{identity.displayName}</span>}
        {demoApi ? <>
          <span className="ipam-badge">デモ環境（ブラウザ内実行）</span>
          <button type="button" disabled={!active || saving} onClick={async () => {
            try { await demoApi.resetDemo(); onReset() }
            catch (cause) { setError(errorText(cause)) }
          }}>初期状態に戻す</button>
        </> : identity && identity.authMode !== 'none' && <button type="button" onClick={async () => {
          try { await api.logout(); window.location.assign('/login') }
          catch (cause) { setError(errorText(cause)) }
        }}>ログアウト</button>}
      </div>
    </header>
    {error && <div className="status-banner danger" role="alert">{error}</div>}
    {active ? <Explorer key={active.id} api={snapshotApi} immutable={active.isImmutable}
      tools={!active.isImmutable && <button type="button" onClick={() => {
        setName(''); setSaveError(''); setSnapshotDialog(true)
      }}>設計として保存</button>} />
      : <main className="empty-workspace">
        <p role="status">{error ? 'ワークスペース情報を読み込めませんでした。' : !workspaces
          ? 'ワークスペースを読み込み中…' : !workspaces.length ? '利用できるワークスペースがありません。'
            : snapshots ? '利用できるスナップショットがありません。' : 'スナップショットを読み込み中…'}</p>
      </main>}
    {snapshotDialog && active && <Dialog title="設計スナップショットを作成" busy={saving} close={() => setSnapshotDialog(false)}>
      <form className="dialog-form" onSubmit={async event => {
        event.preventDefault()
        setSaving(true); setSaveError('')
        try {
          const saved = await api.createSnapshot(workspaceId, { name: name.trim(), kind: 'design', baseSnapshotId: snapshotId })
          setSnapshots(current => [...(current ?? []), saved])
          setSnapshotId(saved.id); setSnapshotDialog(false)
        } catch (cause) {
          setSaveError(errorText(cause))
        } finally {
          setSaving(false)
        }
      }}>
        <label>名前<input required value={name} disabled={saving} onChange={event => setName(event.target.value)} /></label>
        {saveError && <p role="alert" className="danger">{saveError}</p>}
        <div className="dialog-actions"><button className="primary" disabled={saving || !name.trim()}>作成する</button></div>
      </form>
    </Dialog>}
  </div>
}

function Root() {
  const [revision, setRevision] = useState(0)
  return <App key={revision} onReset={() => setRevision(current => current + 1)} />
}

createRoot(document.getElementById('root')!).render(<Root />)
