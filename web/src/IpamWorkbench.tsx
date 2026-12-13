import { useId, useMemo, useState, type ReactNode } from 'react'
import { errorText, type SnapshotApi } from './api'
import type { AddressSpace, IPAddress, PrefixSpec, SnapshotExport } from './contracts'
import { Dialog, type EditTarget } from './Dialogs'
import { analyzeOverlaps, calculatePrefixUtilization, cidrContains, findAvailableSubnets, ipInCidr,
  parseCidr, suggestNextAvailableIp } from './ipam'

const roles = {
  container: 'コンテナ', vpc_block: 'VPC ブロック', subnet: 'サブネット', nat_pool: 'NAT プール',
  loopback: 'ループバック', point_to_point: 'ポイントツーポイント', other: 'その他',
} satisfies Record<PrefixSpec['role'], string>
const statuses = { active: '有効', reserved: '予約済み', planned: '計画中', deprecated: '廃止予定', dhcp: 'DHCP' }
const tabs = { prefixes: 'プレフィックス階層', addresses: 'IP アドレス台帳', overlaps: '重複・NAT 解決状況' }
const tabKeys = Object.keys(tabs) as (keyof typeof tabs)[]

function hierarchy(prefixes: PrefixSpec[]) {
  const byKey = new Map(prefixes.map(prefix => [prefix.logicalKey, prefix]))
  const lengths = new Map(prefixes.map(prefix => [prefix, parseCidr(prefix.cidr)?.prefixLen ?? -1]))
  const children = new Map<PrefixSpec | undefined, PrefixSpec[]>()
  for (const prefix of prefixes) {
    const explicit = byKey.get(prefix.parentRef ?? '')
    const parent = explicit && explicit !== prefix && explicit.addressSpaceRef === prefix.addressSpaceRef ? explicit
      : prefixes.filter(item => item.addressSpaceRef === prefix.addressSpaceRef &&
        lengths.get(item)! < lengths.get(prefix)! && cidrContains(item.cidr, prefix.cidr))
        .sort((a, b) => lengths.get(b)! - lengths.get(a)!)[0]
    children.set(parent, [...(children.get(parent) ?? []), prefix])
  }
  const seen = new Set<PrefixSpec>()
  const rows: { prefix: PrefixSpec; depth: number }[] = []
  function visit(prefix: PrefixSpec, depth: number) {
    if (seen.has(prefix)) return
    seen.add(prefix)
    rows.push({ prefix, depth })
    children.get(prefix)?.forEach(child => visit(child, depth + 1))
  }
  children.get(undefined)?.forEach(root => visit(root, 0))
  prefixes.forEach(prefix => visit(prefix, 0))
  return rows
}

function Table({ label, columns, children }: { label: string; columns: string[]; children: ReactNode[] }) {
  return <div className="ipam-table-scroll"><table className="ipam-table" aria-label={label}>
    <thead><tr>{columns.map(column => <th key={column} scope="col">{column}</th>)}</tr></thead>
    <tbody>{children.length ? children : <tr><td colSpan={columns.length}>該当する項目はありません。</td></tr>}</tbody>
  </table></div>
}

function SpaceOptions({ spaces }: { spaces: AddressSpace[] }) {
  return spaces.map(space => <option key={space.logicalKey} value={space.logicalKey}>{space.name}</option>)
}

interface CreateProps { close: () => void; refresh: () => void; api: SnapshotApi }
function CreateDialog({ title, close, refresh, save, ready, children }: Omit<CreateProps, 'api'> & {
  title: string; save: (fields: FormData) => Promise<unknown>; ready: boolean; children: ReactNode
}) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  return <Dialog title={title} close={close} busy={busy}>
    <form className="dialog-form" onSubmit={async event => {
      event.preventDefault()
      if (!ready || busy) return
      const fields = new FormData(event.currentTarget)
      setBusy(true)
      setError('')
      try {
        await save(fields)
        refresh()
        close()
      } catch (cause) {
        setError(errorText(cause))
      } finally {
        setBusy(false)
      }
    }}>
      <fieldset className="ipam-form-fields" disabled={busy}>
        {children}
      </fieldset>
      {error && <p role="alert" className="danger">{error}</p>}
      <div className="dialog-actions"><button className="primary" disabled={busy || !ready}>登録する</button></div>
    </form>
  </Dialog>
}

function SubnetDialog({ parent, prefixes, api, ...dialog }: CreateProps & { parent: PrefixSpec; prefixes: PrefixSpec[] }) {
  const block = parseCidr(parent.cidr)!
  const bits = block.family === 4 ? 32 : 128
  const [length, setLength] = useState(Math.min(bits, Math.max(block.prefixLen + 1, block.family === 4 ? 24 : 64)))
  const [cidr, setCidr] = useState('')
  const occupied = prefixes.filter(prefix => prefix !== parent && prefix.addressSpaceRef === parent.addressSpaceRef &&
    !(cidrContains(prefix.cidr, parent.cidr) && !cidrContains(parent.cidr, prefix.cidr))).map(prefix => prefix.cidr)
  const candidates = findAvailableSubnets(parent.cidr, occupied, length)
  return <CreateDialog {...dialog} title="空き CIDR からプレフィックスを登録" ready={candidates.includes(cidr)} save={fields =>
    api.saveResource('prefixes', { logicalKey: String(fields.get('logicalKey')).trim(), addressSpaceRef: parent.addressSpaceRef,
      parentRef: parent.logicalKey, cidr, role: fields.get('role'), status: fields.get('status') })}>
    <p>親プレフィックス <code>{parent.cidr}</code></p>
    <label>希望プレフィックス長<select value={length} onChange={event => { setLength(Number(event.target.value)); setCidr('') }}>
      {Array.from({ length: bits - block.prefixLen }, (_, index) => block.prefixLen + index + 1)
        .map(value => <option key={value} value={value}>/{value}</option>)}
    </select></label>
    <div className="ipam-chips" aria-label="空き CIDR 候補">{candidates.map(value =>
      <button type="button" className="mono" key={value} aria-pressed={cidr === value} onClick={() => setCidr(value)}>{value}</button>)}</div>
    {!candidates.length && <p role="status">選択した長さの空き CIDR がありません。</p>}
    <label>論理キー<input name="logicalKey" required pattern=".*\S.*" /></label>
    <label>用途<select name="role" defaultValue="subnet">{Object.entries(roles).map(([value, label]) =>
      <option key={value} value={value}>{label}</option>)}</select></label>
    <label>ステータス<select name="status">{(['active', 'reserved', 'planned', 'deprecated'] as const).map(value =>
      <option key={value} value={value}>{statuses[value]}</option>)}</select></label>
  </CreateDialog>
}

function AllocateDialog({ initial, initialSpace, spaces, prefixes, ips, api, ...dialog }: CreateProps & {
  initial?: PrefixSpec; initialSpace: string; spaces: AddressSpace[]; prefixes: PrefixSpec[]; ips: IPAddress[]
}) {
  const [space, setSpace] = useState(initial?.addressSpaceRef || initialSpace || spaces[0]?.logicalKey || '')
  const [prefixKey, setPrefixKey] = useState(initial?.logicalKey ?? '')
  const options = prefixes.filter(prefix => prefix.addressSpaceRef === space && parseCidr(prefix.cidr))
  const prefix = options.find(item => item.logicalKey === prefixKey)
  const address = prefix && suggestNextAvailableIp(prefix.cidr, ips.filter(ip => ip.addressSpaceRef === space).map(ip => ip.address))
  return <CreateDialog {...dialog} title="IP アドレスを割当" ready={!!address} save={fields =>
    api.saveResource('ipAddresses', { logicalKey: String(fields.get('logicalKey')).trim(), addressSpaceRef: space,
      prefixRef: prefixKey, address, status: fields.get('status') })}>
    <label>アドレス空間<select value={space} onChange={event => { setSpace(event.target.value); setPrefixKey('') }}>
      <option value="">空間を選択</option><SpaceOptions spaces={spaces} />
    </select></label>
    <label>所属プレフィックス<select value={prefixKey} onChange={event => setPrefixKey(event.target.value)}>
      <option value="">プレフィックスを選択</option>
      {options.map(item => <option key={item.logicalKey} value={item.logicalKey}>{item.cidr} · {item.logicalKey}</option>)}
    </select></label>
    <label>提案 IP アドレス<input className="mono" value={address || ''} readOnly /></label>
    {prefix && !address && <p role="status">割当可能な IP アドレスがありません。</p>}
    <label>論理キー<input name="logicalKey" required pattern=".*\S.*" /></label>
    <label>ステータス<select name="status">{(['active', 'reserved', 'dhcp', 'deprecated'] as const).map(value =>
      <option key={value} value={value}>{statuses[value]}</option>)}</select></label>
  </CreateDialog>
}

export function IpamWorkbench({ snapshot, api, immutable, refresh, edit, endpoint }: {
  snapshot: SnapshotExport; api: SnapshotApi; immutable: boolean; refresh: () => void;
  edit: (target: EditTarget) => void; endpoint: (ip: IPAddress, direction: 'from' | 'to') => void
}) {
  const tabId = useId()
  const [tab, setTab] = useState<keyof typeof tabs>('prefixes')
  const [space, setSpace] = useState('')
  const [prefixFilter, setPrefixFilter] = useState('')
  const [query, setQuery] = useState('')
  const [modal, setModal] = useState<{ kind: 'subnet'; prefix: PrefixSpec } | { kind: 'allocate'; prefix?: PrefixSpec }>()
  const { addressSpaces: spaces = [], prefixes = [], ipAddresses: ips = [] } = snapshot.document.spec
  const overlaps = useMemo(() => analyzeOverlaps(snapshot), [snapshot])
  const prefixRows = useMemo(() => hierarchy(prefixes).map(row => ({
    ...row, utilization: calculatePrefixUtilization(row.prefix, prefixes, ips),
  })), [prefixes, ips])
  const overlapCounts = new Map<PrefixSpec, number>()
  for (const { prefixA, prefixB } of overlaps) {
    for (const prefix of [prefixA, prefixB]) overlapCounts.set(prefix, (overlapCounts.get(prefix) ?? 0) + 1)
  }

  const spaceName = (key: string) => spaces.find(item => item.logicalKey === key)?.name ?? key
  const matches = (...values: (string | undefined)[]) => values.some(value => value?.toLowerCase().includes(query.trim().toLowerCase()))
  const dialog = { api, refresh, close: () => setModal(undefined) }
  function editButton(group: 'prefixes' | 'ipAddresses', spec: PrefixSpec | IPAddress) {
    const id = snapshot.resourceIds[group]?.[spec.logicalKey]
    return !immutable && <button type="button" disabled={!id} onClick={() => edit({ group, spec, id })}>編集</button>
  }

  return <div className="ipam-workbench">
    <div className="segments" role="tablist" aria-label="IPAM の表示">
      {tabKeys.map((key, index) => <button type="button" role="tab" key={key}
        id={tabId + key} aria-controls={tabId + 'panel'} aria-selected={tab === key} tabIndex={tab === key ? 0 : -1}
        onClick={() => { setTab(key); setQuery('') }} onKeyDown={event => {
          const last = tabKeys.length - 1
          const next = { ArrowLeft: (index + last) % tabKeys.length, ArrowRight: (index + 1) % tabKeys.length,
            Home: 0, End: last }[event.key]
          if (next === undefined) return
          event.preventDefault()
          const button = document.getElementById(tabId + tabKeys[next])
          button?.focus()
          button?.click()
        }}>{tabs[key]}</button>)}
    </div>
    <div id={tabId + 'panel'} role="tabpanel" aria-labelledby={tabId + tab} className="ipam-tab-panel">
      {tab !== 'overlaps' && <div className="ipam-filters">
        <div className="ipam-chips" role="group" aria-label="アドレス空間フィルタ">
          <button type="button" aria-pressed={!space} onClick={() => { setSpace(''); setPrefixFilter('') }}>すべて</button>
          {spaces.map(item => <button type="button" key={item.logicalKey} aria-pressed={space === item.logicalKey}
            onClick={() => { setSpace(item.logicalKey); setPrefixFilter('') }}>{item.name}</button>)}
        </div>
        {tab === 'addresses' && <select aria-label="プレフィックスフィルタ" value={prefixFilter}
          onChange={event => setPrefixFilter(event.target.value)}>
          <option value="">すべてのプレフィックス</option>
          {prefixes.filter(item => !space || item.addressSpaceRef === space).map(item =>
            <option key={item.logicalKey} value={item.logicalKey}>{item.cidr} · {item.logicalKey}</option>)}
        </select>}
        <input type="search" aria-label="キーワード検索" placeholder="キーワード検索" value={query}
          onChange={event => setQuery(event.target.value)} />
        {tab === 'addresses' && !immutable && <button className="primary" type="button" disabled={!prefixes.length}
          onClick={() => setModal({ kind: 'allocate', prefix: prefixes.find(item => item.logicalKey === prefixFilter) })}>IP を割当</button>}
      </div>}
      {tab === 'prefixes' && <Table label={tabs.prefixes} columns={['CIDR', '論理キー', 'アドレス空間', '用途', 'ステータス', '利用率', '割当 IP', '重複', '操作']}>
        {prefixRows.filter(({ prefix }) => (!space || prefix.addressSpaceRef === space) &&
          matches(prefix.cidr, prefix.logicalKey, spaceName(prefix.addressSpaceRef), roles[prefix.role], statuses[prefix.status], prefix.description)
        ).map(({ prefix, depth, utilization }) => {
          const { percent, usedLabel, childCount, ipCount } = utilization
          const block = parseCidr(prefix.cidr)
          const overlapCount = overlapCounts.get(prefix) ?? 0
          return <tr key={prefix.logicalKey}>
            <th scope="row" style={{ paddingInlineStart: `${0.75 + depth * 0.9}rem` }}><code>{prefix.cidr}</code></th>
            <td className="mono">{prefix.logicalKey}</td><td>{spaceName(prefix.addressSpaceRef)}</td>
            <td>{roles[prefix.role]}</td><td>{statuses[prefix.status]}</td>
            <td><div className="ipam-utilization"><progress aria-label={prefix.cidr + ' の利用率'} max={100} value={percent} />
              <strong title={String(percent) + '%'}>{percent > 0 && percent < 0.1 ? '<0.1' : Number(percent.toFixed(1))}%</strong>
              <small>{usedLabel}{childCount > 0 && ` · 子 ${childCount} 件`}</small></div></td>
            <td>{ipCount}</td><td>{overlapCount ? <span className="ipam-badge warning">{overlapCount} 件</span> : '—'}</td>
            <td><div className="ipam-row-actions">{!immutable && <>
              <button type="button" disabled={!block || block.prefixLen === (block.family === 4 ? 32 : 128)}
                onClick={() => setModal({ kind: 'subnet', prefix })}>空き CIDR</button>
              <button type="button" disabled={!block} onClick={() => setModal({ kind: 'allocate', prefix })}>IP 割当</button>
            </>}{editButton('prefixes', prefix)}</div></td>
          </tr>
        })}
      </Table>}
      {tab === 'addresses' && <Table label={tabs.addresses} columns={['IP アドレス', '論理キー', '所属プレフィックス', 'アドレス空間', 'ステータス', '操作']}>
        {ips.filter(ip => !space || ip.addressSpaceRef === space).flatMap(ip => {
          const prefix = ip.prefixRef ? prefixes.find(item => item.logicalKey === ip.prefixRef)
            : prefixes.filter(item => ip.addressSpaceRef === item.addressSpaceRef && ipInCidr(ip.address, item.cidr))
              .sort((a, b) => parseCidr(b.cidr)!.prefixLen - parseCidr(a.cidr)!.prefixLen)[0]
          if ((prefixFilter && prefix?.logicalKey !== prefixFilter) ||
            !matches(ip.address, ip.logicalKey, prefix?.cidr, prefix?.logicalKey, spaceName(ip.addressSpaceRef), statuses[ip.status], ip.dnsName)) return []
          return [<tr key={ip.logicalKey}>
            <th scope="row"><code>{ip.address}</code></th><td className="mono">{ip.logicalKey}</td><td><code>{prefix?.cidr ?? ip.prefixRef ?? '—'}</code></td>
            <td>{spaceName(ip.addressSpaceRef)}</td><td>{statuses[ip.status]}</td>
            <td><div className="ipam-row-actions">
              <button type="button" onClick={() => endpoint(ip, 'from')}>From に設定</button>
              <button type="button" onClick={() => endpoint(ip, 'to')}>To に設定</button>
              {editButton('ipAddresses', ip)}</div></td>
          </tr>]
        })}
      </Table>}
      {tab === 'overlaps' && <Table label={tabs.overlaps} columns={['空間 A / CIDR', '空間 B / CIDR', '解決状況', '関連 NAT ルール']}>
        {overlaps.map(({ spaceA, prefixA, spaceB, prefixB, resolved, natRules }) =>
          <tr key={JSON.stringify([prefixA.logicalKey, prefixB.logicalKey])}>
            <td>{spaceA.name} <code>{prefixA.cidr}</code></td><td>{spaceB.name} <code>{prefixB.cidr}</code></td>
            <td><span className={'ipam-badge ' + (resolved ? 'ipam-resolved' : 'danger')}>{resolved ? 'NAT 変換あり' : '未解決'}</span></td>
            <td>{natRules.length ? <ul>{natRules.map(rule => <li key={rule}><code>{rule}</code></li>)}</ul> : '—'}</td>
          </tr>)}
      </Table>}
    </div>
    {modal?.kind === 'subnet' && <SubnetDialog {...dialog} parent={modal.prefix} prefixes={prefixes} />}
    {modal?.kind === 'allocate' && <AllocateDialog {...dialog} initial={modal.prefix} initialSpace={space}
      spaces={spaces} prefixes={prefixes} ips={ips} />}
  </div>
}
