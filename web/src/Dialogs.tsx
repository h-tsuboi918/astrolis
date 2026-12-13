import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { errorText, type SnapshotApi } from './api'
import { resourceGroups, type ResourceGroup } from './contracts'

export function Dialog({ title, close, busy, children }: {
  title: string; close: () => void; busy: boolean; children: ReactNode
}) {
  const ref = useRef<HTMLDialogElement>(null)
  const titleId = useId()
  useEffect(() => {
    const dialog = ref.current
    dialog?.showModal()
    return () => dialog?.close()
  }, [])
  return <dialog ref={ref} closedby={busy ? 'none' : 'any'} aria-labelledby={titleId}
    onCancel={event => { if (busy) event.preventDefault() }} onClose={close}
    onClick={event => {
      if (busy || event.target !== event.currentTarget || 'closedBy' in HTMLDialogElement.prototype) return
      const { left, right, top, bottom } = event.currentTarget.getBoundingClientRect()
      if (event.clientX < left || event.clientX > right || event.clientY < top || event.clientY > bottom) close()
    }}>
    <header className="dialog-header"><h1 id={titleId}>{title}</h1>
      <button type="button" onClick={close} disabled={busy}>閉じる</button></header>
    {children}
  </dialog>
}

const examples: Record<ResourceGroup, object> = {
  addressSpaces: { logicalKey: '', name: '' },
  prefixes: { logicalKey: '', addressSpaceRef: '', cidr: '', role: 'subnet', status: 'active' },
  ipAddresses: { logicalKey: '', addressSpaceRef: '', address: '', status: 'active' },
  networks: { logicalKey: '', name: '', kind: 'vpc', addressSpaceRef: '', prefixRefs: [] },
  networkFunctions: { logicalKey: '', name: '', kind: 'firewall', provider: 'aws' },
  attachments: { logicalKey: '', name: '', kind: 'router_interface', networkRef: '', status: 'active' },
  connections: { logicalKey: '', name: '', kind: 'vpn', sourceAttachmentRef: '', targetAttachmentRef: '', status: 'active' },
  routeTables: { logicalKey: '', name: '', routingDomainRef: '', kind: 'main', entries: [] },
  natPolicies: { logicalKey: '', name: '', rules: [] },
}

export interface EditTarget { group: ResourceGroup; id?: string; spec?: object }

export function ResourceDialog({ api, target, close, refresh }: {
  api: SnapshotApi; target: EditTarget; close: () => void; refresh: () => void
}) {
  const [group, setGroup] = useState(target.group)
  const [text, setText] = useState(() => JSON.stringify(target.spec ?? examples[target.group], null, 2))
  const [busy, setBusy] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [error, setError] = useState('')

  async function commit(remove: boolean) {
    setBusy(true)
    setError('')
    try {
      if (remove && target.id) {
        await api.deleteResource(group, target.id)
      } else {
        let spec: unknown
        try { spec = JSON.parse(text) }
        catch { throw new Error('JSON の書式を確認してください。') }
        if (!spec || typeof spec !== 'object' || Array.isArray(spec) || !Object.keys(spec).length) {
          throw new Error('リソースのフィールドを JSON オブジェクトで指定してください。')
        }
        await api.saveResource(group, spec, target.id)
      }
      refresh()
      close()
    } catch (cause) {
      setError(errorText(cause))
    } finally {
      setBusy(false)
    }
  }
  return <Dialog title={target.id ? 'リソースを編集' : 'リソースを追加'} close={close} busy={busy}>
    <form className="dialog-form" onSubmit={event => { event.preventDefault(); void commit(deleting) }}>
      <label>リソース種別<select value={group} disabled={!!target.id || busy} onChange={event => {
        const next = event.target.value as ResourceGroup
        setGroup(next); setText(JSON.stringify(examples[next], null, 2))
      }}>
        {Object.entries(resourceGroups).map(([key, item]) => <option key={key} value={key}>{item.label}</option>)}
      </select></label>
      <label>リソース定義（JSON）<textarea className="mono" rows={14} spellCheck={false} value={text}
        disabled={busy || deleting} onChange={event => setText(event.target.value)} /></label>
      {target.id && !deleting && <small>PATCH は記載したフィールドを更新します。フィールドの除去は YAML 同期から行えます。</small>}
      {deleting && <p className="danger" role="status">このリソースをスナップショットから削除します。</p>}
      {error && <p role="alert" className="danger">{error}</p>}
      <div className="dialog-actions">
        {target.id && <button type="button" disabled={busy} onClick={() => setDeleting(!deleting)}>
          {deleting ? '削除を取り消す' : '削除…'}
        </button>}
        <button className={deleting ? 'danger' : 'primary'} disabled={busy}>{deleting ? '削除する' : '保存する'}</button>
      </div>
    </form>
  </Dialog>
}

export function YamlDialog({ api, close, refresh, immutable }: {
  api: SnapshotApi; close: () => void; refresh: () => void; immutable: boolean
}) {
  const [text, setText] = useState('')
  const [exported, setExported] = useState('')
  const [loaded, setLoaded] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    let active = true
    void api.exportYaml().then(yaml => {
      if (active) {
        setText(yaml); setExported(yaml); setLoaded(true)
      }
    }, cause => { if (active) setError(errorText(cause)) })
    return () => { active = false }
  }, [api])

  function download() {
    const url = URL.createObjectURL(new Blob([exported], { type: 'application/yaml' }))
    const link = document.createElement('a')
    link.href = url
    link.download = 'topology.yaml'
    link.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }

  return <Dialog title="YAML 同期" close={close} busy={busy}>
    <form className="dialog-form" onSubmit={async event => {
      event.preventDefault()
      setBusy(true); setError('')
      try {
        await api.importYaml(text)
        refresh(); close()
      } catch (cause) {
        setError(errorText(cause))
      } finally {
        setBusy(false)
      }
    }}>
      <label>スナップショットの YAML<textarea className="mono" rows={19} spellCheck={false} value={text}
        readOnly={immutable || busy} placeholder={loaded ? '' : '読み込み中…'}
        onChange={event => setText(event.target.value)} /></label>
      {!immutable && <label className="file-input">YAML ファイルを開く<input type="file" accept=".yaml,.yml,application/yaml"
        disabled={busy || !loaded} onChange={async event => {
          const file = event.target.files?.[0]
          if (!file) return
          try { setText(await file.text()); setError('') }
          catch { setError('選択したファイルを読み込めませんでした。') }
        }} /></label>}
      {error && <p role="alert" className="danger">{error}</p>}
      <div className="dialog-actions">
        <button type="button" disabled={!loaded} onClick={download}>YAML を書き出す</button>
        {!immutable && <button className="primary" disabled={!loaded || !text.trim() || busy || text === exported}>構成に反映する</button>}
      </div>
    </form>
  </Dialog>
}
