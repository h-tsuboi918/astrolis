import { useEffect, useMemo, useRef } from 'react'
import { Background, BaseEdge, Controls, EdgeLabelRenderer, Handle, MarkerType, Position, ReactFlow,
  getSmoothStepPath, useNodesState, useReactFlow, type Edge, type EdgeProps,
  type Node, type NodeProps, type Connection } from '@xyflow/react'
import type { Hop, Layout, Position as SavedPosition, TopologyEdge, TopologyNode, Viewport } from './contracts'
import type { Geometry } from './layout'
import { verdicts } from './trace'

export const natLabels: Record<string, string> = {
  twice_nat: '2xNAT', static_prefix: '1:1 Prefix', static_host: '1:1 Host',
  dynamic_pool: 'Pool', masquerade: 'PAT', port_translation: 'PAT', identity: '変換なし',
}

export type GraphNode = Pick<TopologyNode, 'id' | 'parentId' | 'data' | 'type'> & { hop?: Hop }
type NodeData = {
  node: GraphNode
  focused: boolean
  blocked: boolean
  uncertain: boolean
  hops: Hop[]
  folded: boolean
  canFold: boolean
  select: () => void
  toggle: () => void
  endpoint?: (direction: 'from' | 'to') => void
}
type CanvasNode = Node<NodeData, 'topology'>
type CanvasEdge = Edge<{ kind: string }, 'topology'>

const nodeNames: Record<string, string> = {
  cloudAccount: 'アカウント', networkGroup: 'ネットワーク', networkFunction: 'ネットワーク機能',
  attachment: '接続境界', prefixBlock: 'プレフィックス', routeTableNode: 'ルートテーブル', traceHop: 'ホップ',
}
function NetworkNode({ data, selected }: NodeProps<CanvasNode>) {
  const { node, focused, blocked, uncertain, hops, folded, canFold, select, toggle, endpoint } = data
  const { data: d, type } = node
  const modes = d.natModes.map(mode => natLabels[mode] ?? mode)
  const translations = [...new Set(hops.flatMap(hop => hop.translationSummary ? [hop.translationSummary] : []))]
  return <div className={`graph-node ${selected ? 'selected' : ''} ${focused ? 'highlighted' : ''} ${blocked ? 'blocked' : ''}`}
    data-space={d.addressSpaceKey} data-kind={type}>
    <Handle type="target" position={node.hop ? Position.Left : Position.Top} />
    <div className="node-heading">
      <span>{d.provider || nodeNames[type]}</span>
      {canFold && <button type="button" className="nodrag" aria-expanded={!folded} onClick={event => {
        event.stopPropagation(); toggle()
      }}>{folded ? '展開' : '折りたたむ'}</button>}
    </div>
    <strong className="node-name" title={d.label}>{d.label}</strong>
    {(d.addressSpaceName || d.cidrs.length > 0) && <div className="node-address">
      {d.addressSpaceName} <code>{d.cidrs[0]}</code>
    </div>}
    <div className="node-badges">
      {d.hasOverlap && <span className="tag warning" title={d.overlapSpaces.join('、')}>重複 CIDR</span>}
      {(d.securityCompleteness === 'incomplete' || uncertain) && <span className="tag warning">ルール未収集</span>}
      {modes.length > 0 && <button type="button" className="tag nat nodrag" onClick={event => {
        event.stopPropagation(); select()
      }}>{modes.join(' / ')}</button>}
      {hops.length > 0 && <span className="tag nat" aria-label="ホップ順">{hops.map(hop => hop.hopIndex + 1).join('・')}</span>}
      {translations.length > 0 && <span className="tag nat" title={translations.join(' / ')}>NAT 変換</span>}
      {blocked && <span className="tag danger" title={hops.find(hop => hop.status === 'unreachable')?.reason}>✕ ここで遮断</span>}
      {node.hop && <span>{verdicts[node.hop.status]}</span>}
    </div>
    {endpoint && <div className="node-actions nodrag">
      <button type="button" onClick={event => { event.stopPropagation(); endpoint('from') }}>From に設定</button>
      <button type="button" onClick={event => { event.stopPropagation(); endpoint('to') }}>To に設定</button>
    </div>}
    <Handle type="source" position={node.hop ? Position.Right : Position.Bottom} />
  </div>
}

function Wire({ label, markerEnd, style, ...edge }: EdgeProps<CanvasEdge>) {
  const [path, x, y] = getSmoothStepPath(edge)
  return <>
    <BaseEdge id={edge.id} path={path} markerEnd={markerEnd} style={style} />
    {label && <EdgeLabelRenderer>
      <span className={`wire-label ${edge.data?.kind ?? ''}`}
        style={{ transform: `translate(-50%, -50%) translate(${x}px, ${y}px)`, opacity: style?.opacity }}>
        {label}
      </span>
    </EdgeLabelRenderer>}
  </>
}

const nodeTypes = { topology: NetworkNode }
const edgeTypes = { topology: Wire }

export function Canvas({ nodes, edges, geometry, layout, selected, highlights, traceEdges, hops, blocked, uncertain,
  focus, selectNode, selectEdge, toggle, endpoint, save, connect, trace }: {
  nodes: GraphNode[]; edges: TopologyEdge[]; geometry: Map<string, Geometry>; layout: Layout
  selected?: string; highlights: Set<string>; traceEdges?: Set<string>; hops: Map<string, Hop[]>
  blocked?: string; uncertain?: Set<string>; focus?: { id: string }
  selectNode: (id: string) => void; selectEdge: (id: string) => void
  toggle: (id: string, viewport: Viewport) => void; endpoint: (node: GraphNode, direction: 'from' | 'to') => void
  save: (id: string, position: SavedPosition, viewport: Viewport) => void
  connect?: (connection: Connection) => void; trace: boolean
}) {
  const flow = useReactFlow<CanvasNode, CanvasEdge>()
  const [rendered, setRendered, onNodesChange] = useNodesState<CanvasNode>([])
  const lastGeometry = useRef<Map<string, Geometry> | null>(null)
  const lastFocus = useRef<typeof focus>(undefined)

  useEffect(() => {
    const indexed = new Map(nodes.map(node => [node.id, node]))
    const parents = new Set(nodes.map(node => node.parentId))
    const spotlight = new Set(highlights)
    for (const id of highlights) {
      let parent = indexed.get(id)?.parentId
      while (parent) {
        spotlight.add(parent)
        parent = indexed.get(parent)?.parentId
      }
    }
    setRendered(nodes.flatMap(node => {
      const placed = geometry.get(node.id)
      if (!placed) return []
      const focused = spotlight.has(node.id)
      const folded = layout.collapsedNodes.includes(node.id)
      const canFold = folded || parents.has(node.id)
      return [{
        id: node.id,
        type: 'topology',
        parentId: node.parentId,
        position: trace ? placed : layout.nodePositions[node.id] ?? placed,
        style: { width: placed.width, height: placed.height, opacity: highlights.size && !focused ? 0.22 : 1 },
        selected: selected === node.id,
        draggable: !trace,
        data: {
          node, focused, blocked: blocked === node.id, uncertain: !!uncertain?.has(node.id),
          hops: node.hop ? [node.hop] : hops.get(node.id) ?? [],
          folded, canFold, select: () => selectNode(node.id), toggle: () => toggle(node.id, flow.getViewport()),
          endpoint: node.id.startsWith('net:') || node.type === 'attachment'
            ? direction => endpoint(node, direction) : undefined,
        },
      }]
    }))
  }, [nodes, geometry, layout, selected, highlights, hops, blocked, uncertain, selectNode, toggle, endpoint, trace, setRendered, flow])

  useEffect(() => {
    if (!rendered.length || geometry === lastGeometry.current ||
      !rendered.every(node => geometry.has(node.id))) return
    lastGeometry.current = geometry
    const frame = requestAnimationFrame(() => { void flow.fitView({ padding: 0.12, maxZoom: 1 }) })
    return () => cancelAnimationFrame(frame)
  }, [flow, geometry, rendered])

  useEffect(() => {
    if (focus && focus !== lastFocus.current && rendered.some(node => node.id === focus.id)) {
      lastFocus.current = focus
      void flow.fitView({ nodes: [{ id: focus.id }], padding: 0.32, maxZoom: 1.15 })
    }
  }, [focus, flow, rendered])

  const renderedEdges = useMemo<CanvasEdge[]>(() => edges.map(edge => {
    const { edgeKind, bgpAdvertisement, natSummary } = edge.data
    const isolated = edgeKind === 'isolated'
    const active = trace || !!traceEdges?.has(edge.id)
    const filtered = !!traceEdges || highlights.size > 0
    const highlighted = active || (!traceEdges && highlights.has(edge.source) && highlights.has(edge.target))
    const attachment = nodes.find(node => node.id === edge.source && node.data.isolated) ??
      nodes.find(node => node.id === edge.target && node.data.isolated)
    const label = [
      isolated ? `⊘ 経路分離${attachment?.data.associatedRouteTableKey ? ' (' + attachment.data.associatedRouteTableKey + ')' : ''}` : '',
      bgpAdvertisement ? 'BGP広告: ' + bgpAdvertisement.replace(' → ', ' ↦ ') : edge.label,
      !bgpAdvertisement && natSummary ? natSummary : '',
    ].filter(Boolean).join(' · ')
    const emphasized = active || !!natSummary || edgeKind === 'bgp_translated'
    const stroke = emphasized ? 'var(--signal)' : edgeKind === 'overlap' ? 'var(--danger)'
      : edgeKind === 'indeterminate' ? 'var(--warning)' : 'var(--wire)'
    const opacity = filtered && !highlighted ? 0.22 : isolated && !active ? 0.65 : 1
    return {
      id: edge.id, source: edge.source, target: edge.target, type: 'topology', label,
      animated: active,
      markerEnd: active ? { type: MarkerType.ArrowClosed, color: stroke } : undefined,
      style: { stroke, strokeWidth: emphasized ? 2.5 : 1.5, opacity,
        strokeDasharray: isolated || edgeKind === 'overlap' || edgeKind === 'indeterminate' ? '6 5'
          : edge.id.startsWith('propagation:') ? '2 4' : undefined },
      data: { kind: edgeKind },
    }
  }), [edges, highlights, nodes, trace, traceEdges])

  return <ReactFlow<CanvasNode, CanvasEdge> nodes={rendered} edges={renderedEdges} nodeTypes={nodeTypes} edgeTypes={edgeTypes}
    onNodesChange={onNodesChange} onNodeClick={(_, node) => selectNode(node.id)}
    onEdgeClick={(_, edge) => selectEdge(edge.id)}
    onNodeDragStop={(_, node) => save(node.id, node.position, flow.getViewport())}
    onConnect={connect} nodesConnectable={!!connect} edgesReconnectable={false}
    deleteKeyCode={null} colorMode="system" minZoom={0.08} maxZoom={2} proOptions={{ hideAttribution: true }}
    ariaLabelConfig={{
      'node.a11yDescription.default': 'Enter またはスペースで選択します。',
      'node.a11yDescription.keyboardDisabled': 'Enter またはスペースで選択します。',
      'edge.a11yDescription.default': 'Enter またはスペースで選択します。',
      'controls.ariaLabel': '表示操作', 'controls.zoomIn.ariaLabel': '拡大',
      'controls.zoomOut.ariaLabel': '縮小', 'controls.fitView.ariaLabel': '全体を表示',
    }}>
    <Background gap={22} size={1.4} color="var(--grid-dot)" />
    <Controls showInteractive={false} />
  </ReactFlow>
}
