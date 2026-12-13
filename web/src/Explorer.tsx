import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { ReactFlowProvider, type Connection } from '@xyflow/react'
import { errorText, type SnapshotApi } from './api'
import { Canvas, type GraphNode } from './Canvas'
import { views, type Hop, type Layout, type LookupResult, type SnapshotExport, type TopologyEdge,
  type TopologyView, type TraceRequest, type TraceResult, type ViewKind } from './contracts'
import { ResourceDialog, YamlDialog, type EditTarget } from './Dialogs'
import { LookupDetails, NodeDetails, nodeAttachments, TraceDetails } from './Inspector'
import { IpamWorkbench } from './IpamWorkbench'
import { autoLayout, visibleGraph, type Geometry } from './layout'
import { buildTraceQuery, defaultTraceSettings, emptyEndpoint, PathQueryBar, type Endpoint, type TraceSettings } from './PathQueryBar'
import { spaceNames, traceEdgeLabel, traceRows } from './trace'

const emptyLayout: Layout = { nodePositions: {}, collapsedNodes: [], viewport: { x: 0, y: 0, zoom: 1 } }
const viewKinds = Object.keys(views) as ViewKind[]
const nodeResourceGroups: Partial<Record<string, EditTarget['group']>> = {
  net: 'networks', fn: 'networkFunctions', att: 'attachments', space: 'addressSpaces', prefix: 'prefixes', rtb: 'routeTables',
}

function ViewTabs({ kind, select }: { kind: ViewKind; select: (kind: ViewKind) => void }) {
  function navigate(event: KeyboardEvent, index: number) {
    const next = { ArrowLeft: (index + 4) % 5, ArrowRight: (index + 1) % 5, Home: 0, End: 4 }[event.key]
    if (next === undefined) return
    event.preventDefault()
    select(viewKinds[next])
    document.getElementById('view-' + viewKinds[next])?.focus()
  }
  return <div role="tablist" aria-label="構成図のビュー" className="segments">
    {viewKinds.map((item, index) => <button type="button" key={item} id={'view-' + item} role="tab"
      aria-selected={kind === item} aria-controls="graph-panel" tabIndex={kind === item ? 0 : -1}
      onKeyDown={event => navigate(event, index)} onClick={() => select(item)}>{views[item]}</button>)}
  </div>
}

function useProjection(api: SnapshotApi, kind: ViewKind | undefined, revision: number, report: (error: unknown) => void) {
  const [projection, setProjection] = useState<TopologyView>()
  const [layout, setLayout] = useState<Layout>(emptyLayout)
  const latest = useRef(layout)
  const pending = useRef<Promise<unknown>>(Promise.resolve())

  useEffect(() => {
    setProjection(undefined)
    if (!kind) return
    const controller = new AbortController()
    void pending.current.then(() => api.view(kind, controller.signal)).then(result => {
      if (controller.signal.aborted) return
      const saved = { ...emptyLayout, collapsedNodes: result.collapsedNodes,
        nodePositions: Object.fromEntries(result.nodes.filter(node => node.pinned).map(node => [node.id, node.position])) }
      latest.current = saved
      setLayout(saved)
      setProjection(result)
    }).catch(error => { if (!controller.signal.aborted) report(error) })
    return () => controller.abort()
  }, [api, kind, revision, report])

  const saveLayout = useCallback((change: (current: Layout) => Layout) => {
    if (!kind) return
    const next = change(latest.current)
    latest.current = next
    setLayout(next)
    pending.current = pending.current.then(() => api.layout(kind, next)).catch(report)
  }, [api, kind, report])

  return { projection: projection?.viewKind === kind ? projection : undefined, layout, saveLayout }
}

export function Explorer({ api, immutable, tools }: { api: SnapshotApi; immutable: boolean; tools: React.ReactNode }) {
  const [kind, setKind] = useState<ViewKind>('logical')
  const [ipamGraph, setIpamGraph] = useState(false)
  const ipamLedger = kind === 'ipam' && !ipamGraph
  const [revision, setRevision] = useState(0)
  const [snapshot, setSnapshot] = useState<SnapshotExport>()
  const [error, setError] = useState('')
  const report = useCallback((cause: unknown) => setError(errorText(cause)), [])
  const { projection, layout, saveLayout } = useProjection(api, ipamLedger ? undefined : kind, revision, report)
  const [geometry, setGeometry] = useState<Map<string, Geometry>>(new Map())
  const [selected, setSelected] = useState<{ node?: string; edge?: string }>({})
  const [focus, setFocus] = useState<{ id: string }>()
  const [attachmentKey, setAttachmentKey] = useState('')
  const [from, setFrom] = useState(emptyEndpoint)
  const [to, setTo] = useState(emptyEndpoint)
  const [traceSettings, setTraceSettings] = useState<TraceSettings>(defaultTraceSettings)
  const [trace, setTrace] = useState<TraceResult>()
  const [busy, setBusy] = useState(false)
  const [inspector, setInspector] = useState<'detail' | 'trace'>('detail')
  const [ip, setIp] = useState('')
  const [lookup, setLookup] = useState<LookupResult>()
  const [searchError, setSearchError] = useState('')
  const [yamlOpen, setYamlOpen] = useState(false)
  const [edit, setEdit] = useState<EditTarget>()
  const traceRequest = useRef<AbortController | null>(null)

  useEffect(() => {
    const controller = new AbortController()
    void api.document(controller.signal).then(data => {
      if (!controller.signal.aborted) setSnapshot(data)
    }).catch(cause => { if (!controller.signal.aborted) report(cause) })
    return () => controller.abort()
  }, [api, revision, report])

  useEffect(() => {
    const controller = new AbortController()
    setLookup(undefined)
    setSearchError('')
    const query = ip.trim()
    if (!query || !snapshot) return
    const timer = setTimeout(() => {
      void api.lookup(query, controller.signal)
        .then(value => { if (!controller.signal.aborted) setLookup(value) })
        .catch(cause => { if (!controller.signal.aborted) setSearchError(errorText(cause)) })
    }, 260)
    return () => { clearTimeout(timer); controller.abort() }
  }, [api, ip, snapshot])

  useEffect(() => () => traceRequest.current?.abort(), [])

  function clearTrace() {
    traceRequest.current?.abort()
    setTrace(undefined)
    setBusy(false)
    setInspector('detail')
  }

  async function run(query: TraceRequest) {
    traceRequest.current?.abort()
    const controller = new AbortController()
    traceRequest.current = controller
    setError('')
    setBusy(true)
    try {
      const result = await api.trace(query, controller.signal)
      if (!controller.signal.aborted) {
        setTrace(result)
        setInspector('trace')
        if (kind !== 'logical' && kind !== 'trace') setKind('logical')
      }
    } catch (cause) {
      if (!controller.signal.aborted) report(cause)
    } finally {
      if (!controller.signal.aborted) setBusy(false)
    }
  }

  const traceMode = kind === 'trace'
  const rows = useMemo(() => traceRows(trace?.forwardHops.root ?? null), [trace])
  const attachmentNodes = useMemo(() => {
    const ids = new Set(projection?.nodes.map(node => node.id))
    return new Map((snapshot?.document.spec.attachments ?? []).flatMap(attachment => {
      const id = 'att:' + attachment.logicalKey
      const target = 'fn:' + attachment.networkFunctionRef
      return attachment.networkFunctionRef && !ids.has(id) && ids.has(target) ? [[id, target] as const] : []
    }))
  }, [projection, snapshot])
  const hops = useMemo(() => {
    const entries = new Map<string, Hop[]>()
    const returnFailures = traceRows(trace?.returnPath.root ?? null).filter(({ hop }) => hop.status !== 'reachable')
    for (const { hop } of [...rows, ...returnFailures]) {
      const id = attachmentNodes.get(hop.nodeId) ?? hop.nodeId
      entries.set(id, [...(entries.get(id) ?? []), hop])
    }
    return entries
  }, [rows, trace, attachmentNodes])

  const projectedNodes = useMemo(() => (projection?.nodes ?? []).map(node => {
    if (kind !== 'logical' || node.type !== 'attachment' || node.parentId || !snapshot) return node
    const { spec } = snapshot.document
    const attachment = spec.attachments?.find(item => item.logicalKey === node.data.logicalKey)
    const account = spec.networks?.find(item => item.logicalKey === attachment?.networkRef)?.cloudAccountRef ??
      spec.networkFunctions?.find(item => item.logicalKey === attachment?.networkFunctionRef)?.cloudAccountRef
    const parentId = account && projection?.nodes.some(item => item.id === 'acct:' + account) ? 'acct:' + account : undefined
    return { ...node, parentId }
  }), [kind, projection, snapshot])
  const parents = useMemo(() => new Map(projectedNodes.map(node => [node.id, node.parentId])), [projectedNodes])

  const graph = useMemo(() => {
    if (!traceMode) return visibleGraph(projectedNodes, projection?.edges ?? [], layout.collapsedNodes)
    const names = snapshot ? spaceNames(snapshot) : {}
    const nodes: GraphNode[] = rows.map(({ id, hop }) => {
      const original = projection?.nodes.find(item => item.id === (attachmentNodes.get(hop.nodeId) ?? hop.nodeId))
      return {
        id, type: 'traceHop', hop, data: {
          label: hop.nodeLabel || hop.nodeId || '送信元', logicalKey: original?.data.logicalKey || hop.nodeId,
          resourceId: original?.data.resourceId ?? '', resourceKind: hop.nodeKind, addressSpaceId: hop.state.srcSpaceId,
          addressSpaceKey: original?.data.addressSpaceKey ?? '', addressSpaceName: names[hop.state.srcSpaceId] ?? '',
          cidrs: [hop.state.srcPrefix], hasOverlap: false, overlapSpaces: [], isolated: false,
          natModes: [], natRuleSummaries: [], routeAdvertisements: [], propagatedRouteTableKeys: [],
        },
      }
    })
    const rowHops = new Map(rows.map(row => [row.id, row.hop]))
    const edges: TopologyEdge[] = rows.flatMap(({ id, parent, hop }) => parent ? [{
      id: 'hop:' + id, source: parent, target: id, label: traceEdgeLabel(rowHops.get(parent)!, hop), data: { edgeKind: 'trace' },
    }] : [])
    return { nodes, edges }
  }, [traceMode, projectedNodes, projection, layout.collapsedNodes, rows, snapshot, attachmentNodes])

  useEffect(() => {
    let active = true
    void autoLayout(graph.nodes, graph.edges, traceMode).then(next => {
      if (active) setGeometry(next)
    }).catch(() => { if (active) setError('構成図の自動整列に失敗しました。') })
    return () => { active = false }
  }, [graph, traceMode])

  const highlights = useMemo(() => {
    const ids = new Set<string>()
    if (!traceMode) {
      if (kind === 'logical') trace?.highlightNodeIds.forEach(id => ids.add(id))
      lookup?.prefixes.forEach(match => match.matchedNodeIds.forEach(id => ids.add(id)))
      lookup?.aliases.forEach(alias => alias.highlightNodeIds.forEach(id => ids.add(id)))
      for (const id of ids) {
        let parent = parents.get(id)
        while (parent) {
          if (layout.collapsedNodes.includes(parent)) ids.add(parent)
          parent = parents.get(parent)
        }
      }
    }
    return ids
  }, [trace, traceMode, kind, lookup, parents, layout.collapsedNodes])

  const traceEdges = useMemo(() => kind === 'logical' && trace ? new Set(trace.highlightEdgeIds) : undefined, [kind, trace])
  const uncertain = useMemo(() => new Set(trace?.indeterminateAtNodeIds?.map(id => attachmentNodes.get(id) ?? id)), [trace, attachmentNodes])
  const blockedID = trace?.blockedAtNodeId
  const selectedNodeID = traceMode ? rows.find(row => row.id === selected.node)?.hop.nodeId : selected.node
  const visibleNode = projection?.nodes.find(node => node.id === (selectedNodeID && (attachmentNodes.get(selectedNodeID) ?? selectedNodeID)))
  const visibleEdge = projection?.edges.find(edge => edge.id === selected.edge)
  const editGroup = visibleNode ? nodeResourceGroups[visibleNode.id.split(':')[0]] :
    visibleEdge?.data.connectionKey ? 'connections' : visibleEdge?.data.natSummary ? 'natPolicies' : undefined
  const editKey = visibleNode?.data.logicalKey ?? visibleEdge?.data.connectionKey ?? visibleEdge?.data.natSummary
  const editable = snapshot && editGroup && editKey && !immutable ? snapshot.document.spec[editGroup]?.find(item => item.logicalKey === editKey) : undefined
  const resourceId = editGroup && editKey ? snapshot?.resourceIds[editGroup]?.[editKey] : undefined

  function chooseView(next: ViewKind) {
    setKind(next)
    setSelected({})
    setFocus(undefined)
    if (next === 'trace' && trace) setInspector('trace')
  }

  function focusNode(id: string) {
    const ancestors = new Set<string>()
    let parent = parents.get(id)
    while (parent) {
      ancestors.add(parent)
      parent = parents.get(parent)
    }
    if (layout.collapsedNodes.some(item => ancestors.has(item))) {
      saveLayout(current => ({ ...current, collapsedNodes: current.collapsedNodes.filter(item => !ancestors.has(item)) }))
    }
    setFocus({ id })
  }

  function refresh() {
    clearTrace(); setSelected({}); setFocus(undefined); setAttachmentKey('')
    setRevision(value => value + 1)
  }

  function submitTrace(source: Endpoint, target: Endpoint, settings: TraceSettings) {
    if (!source.spaceId || !source.address.trim() || !target.spaceId || !target.address.trim()) return
    try {
      void run(buildTraceQuery(source, target, settings))
    } catch (error) {
      report(error)
    }
  }

  function endpoint(node: GraphNode, direction: 'from' | 'to') {
    if (!snapshot) return
    const related = nodeAttachments(snapshot, projection?.nodes.find(item => item.id === node.id))
    const networkKey = related.find(item => item.networkRef)?.networkRef
    const chosen = node.data.addressSpaceId ? node
      : projection?.nodes.find(item => item.id === 'net:' + networkKey)
    const spaceId = chosen?.data.addressSpaceId || ''
    const address = chosen?.data.sampleIp || ''
    if (!spaceId || !address) {
      setError('このノードに代表 IP がありません。From または To にアドレスを入力してください。')
      return
    }
    setEndpoint({ spaceId, address }, direction)
  }

  function setEndpoint(value: Endpoint, direction: 'from' | 'to') {
    setError('')
    if (direction === 'from') {
      setFrom(value)
      submitTrace(value, to, traceSettings)
    } else {
      setTo(value)
      submitTrace(from, value, traceSettings)
    }
  }

  function connect(connection: Connection) {
    const source = projection?.nodes.find(node => node.id === connection.source)
    const target = projection?.nodes.find(node => node.id === connection.target)
    if (!source || !target || source.id === target.id) return
    const pair = [source, target]
    if (pair.every(node => node.type === 'attachment')) {
      setEdit({ group: 'connections', spec: { logicalKey: '', name: '', kind: 'vpn', status: 'active',
        sourceAttachmentRef: source.data.logicalKey, targetAttachmentRef: target.data.logicalKey } })
    } else {
      const network = pair.find(node => node.id.startsWith('net:'))
      const fn = pair.find(node => node.id.startsWith('fn:'))
      if (network && fn) {
        setEdit({ group: 'attachments', spec: { logicalKey: '', name: '', kind: 'tgw_vpc', status: 'active',
          networkRef: network.data.logicalKey, networkFunctionRef: fn.data.logicalKey } })
      } else {
        setError('アタッチメント同士、またはネットワークとネットワーク機能を接続してください。')
      }
    }
  }

  return <>
    {snapshot && <PathQueryBar snapshot={snapshot} from={from} to={to} setFrom={setFrom} setTo={setTo}
      settings={traceSettings} setSettings={setTraceSettings} submit={submitTrace} clear={clearTrace} busy={busy} />}
    {error && <div className="status-banner danger" role="alert"><span>{error}</span>
      <button type="button" onClick={() => setError('')}>閉じる</button></div>}
    <div className={ipamLedger ? 'workspace-body ipam-layout' : 'workspace-body'}>
      <main className="explorer">
        <div className="toolbar">
          <ViewTabs kind={kind} select={chooseView} />
          {kind === 'ipam' && <div className="segments" role="group" aria-label="アドレス管理の表示">
            <button type="button" aria-pressed={ipamLedger} onClick={() => setIpamGraph(false)}>台帳表示</button>
            <button type="button" aria-pressed={ipamGraph} onClick={() => setIpamGraph(true)}>グラフ表示</button>
          </div>}
          {!ipamLedger && <search className="toolbar-search">
            <input type="search" className="mono" placeholder="IP アドレス検索"
              aria-label="IP アドレス検索" value={ip} onChange={event => setIp(event.target.value)} />
          </search>}
          <div className="toolbar-actions">
            {!ipamLedger && <button type="button" disabled={!projection || traceMode}
              onClick={() => saveLayout(current => ({ ...current, nodePositions: {} }))}>自動整列に戻す</button>}
            {!immutable && <button type="button" disabled={!snapshot}
              onClick={() => setEdit({ group: 'networks' })}>リソースを追加</button>}
            <button type="button" disabled={!snapshot} onClick={() => setYamlOpen(true)}>YAML 同期</button>
            {tools}
          </div>
        </div>
        <section id="graph-panel" role="tabpanel" aria-labelledby={'view-' + kind} className={ipamLedger ? 'ipam-panel' : 'canvas'}>
          {ipamLedger ? snapshot ? <IpamWorkbench snapshot={snapshot} api={api} immutable={immutable} refresh={refresh}
            edit={setEdit} endpoint={(ip, direction) => setEndpoint({
              spaceId: snapshot.resourceIds.addressSpaces?.[ip.addressSpaceRef] ?? ip.addressSpaceRef, address: ip.address,
            }, direction)} /> : <p role="status">{error ? '台帳を読み込めませんでした。' : '台帳を読み込み中…'}</p> : <>
            <ReactFlowProvider><Canvas
              nodes={graph.nodes} edges={graph.edges} geometry={geometry} layout={layout} trace={traceMode}
              selected={selected.node} highlights={highlights} traceEdges={traceEdges} hops={hops}
              blocked={traceMode ? rows.find(row => row.hop.status === 'unreachable')?.id : blockedID && (attachmentNodes.get(blockedID) ?? blockedID)}
              uncertain={traceMode ? undefined : uncertain} focus={focus}
              selectNode={id => { setSelected({ node: id }); setAttachmentKey(''); setInspector(traceMode ? 'trace' : 'detail') }}
              selectEdge={id => { setSelected({ edge: id }); setAttachmentKey(''); setInspector(traceMode ? 'trace' : 'detail') }}
              toggle={(id, viewport) => saveLayout(current => ({ ...current, viewport, collapsedNodes: current.collapsedNodes.includes(id)
                ? current.collapsedNodes.filter(item => item !== id) : [...current.collapsedNodes, id] }))}
              endpoint={endpoint}
              save={(id, position, viewport) => saveLayout(current => ({
                ...current, viewport, nodePositions: { ...current.nodePositions, [id]: position },
              }))}
              connect={kind === 'logical' && !immutable ? connect : undefined}
            /></ReactFlowProvider>
            {!graph.nodes.length && <p className="canvas-message" role="status">{traceMode
              ? trace ? '表示できるホップがありません。' : 'From と To を指定して経路を解析してください。'
              : projection ? 'このビューに表示するリソースがありません。' : error ? '構成図を読み込めませんでした。' : '構成図を読み込み中…'}</p>}
          </>}
        </section>
        {!ipamLedger && projection && <footer className="canvas-footer">
          <span>空間 <strong>{projection.summary.addressSpaceCount}</strong></span>
          <span>重複 <strong>{projection.summary.overlapPairCount}</strong></span>
          <span>NAT ルール <strong>{projection.summary.natRuleCount}</strong></span>
          <span>経路分離 <strong>{projection.summary.isolatedAttachmentCount}</strong></span>
        </footer>}
      </main>
      {!ipamLedger && <aside className="inspector" aria-label="インスペクタ">
        <div className="inspector-header"><h2>インスペクタ</h2>
          <div className="segments" aria-label="インスペクタの表示">
            <button type="button" aria-pressed={inspector === 'detail'} onClick={() => setInspector('detail')}>構成詳細</button>
            <button type="button" aria-pressed={inspector === 'trace'} disabled={!trace} onClick={() => setInspector('trace')}>経路結果</button>
          </div>
        </div>
        {inspector === 'detail' && <><div className="inspector-section">
          <h3>IP 変換を試す</h3>
          <div className="sample-addresses">{['10.0.1.25', '172.20.1.25', '172.16.10.10'].map(address =>
            <button className="mono" key={address} type="button" onClick={() => setIp(address)}>{address}</button>)}</div>
          {searchError && <p role="status" className="warning">{searchError}</p>}
        </div>
        {lookup && <LookupDetails lookup={lookup} />}</>}
        {inspector === 'trace' && trace && snapshot
          ? <TraceDetails snapshot={snapshot} result={trace} focus={(rowId, nodeId) => {
            if (kind !== 'trace' && kind !== 'logical') {
              setKind('logical')
              const key = snapshot.document.spec.attachments?.find(item => 'att:' + item.logicalKey === nodeId)?.networkFunctionRef
              setFocus({ id: key ? 'fn:' + key : nodeId })
            } else focusNode(traceMode ? rowId : attachmentNodes.get(nodeId) ?? nodeId)
          }} />
          : snapshot && <NodeDetails snapshot={snapshot} node={visibleNode} edge={visibleEdge}
            attachmentKey={attachmentKey} selectAttachment={key => {
              setAttachmentKey(key)
              if (key) focusNode(attachmentNodes.get('att:' + key) ?? 'att:' + key)
            }}
            edit={editGroup && resourceId && editable ? () => setEdit({ group: editGroup, id: resourceId, spec: editable }) : undefined} />}
      </aside>}
    </div>
    {edit && <ResourceDialog api={api} target={edit} close={() => setEdit(undefined)} refresh={refresh} />}
    {yamlOpen && <YamlDialog api={api} close={() => setYamlOpen(false)} refresh={refresh} immutable={immutable} />}
  </>
}
