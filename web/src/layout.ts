import ELK, { type ElkNode } from 'elkjs/lib/elk.bundled.js'
import type { Position, TopologyEdge, TopologyNode } from './contracts'

type LayoutNode = Pick<TopologyNode, 'id' | 'parentId'> & Partial<Pick<TopologyNode, 'type' | 'data'>>
export type Geometry = Position & { width: number; height: number }

export function chooseEdgeHandles(source: Geometry & { icon?: boolean }, target: Geometry & { icon?: boolean }, trace: boolean) {
  if (trace) return { sourceHandle: 'right', targetHandle: 'left' }
  const dx = target.x + target.width / 2 - (source.x + source.width / 2)
  const dy = target.y + (target.icon ? 28 : target.height / 2) - (source.y + (source.icon ? 28 : source.height / 2))
  if (Math.abs(dx) >= Math.abs(dy) * 0.75) {
    return dx >= 0 ? { sourceHandle: 'right', targetHandle: 'left' } : { sourceHandle: 'left', targetHandle: 'right' }
  }
  return dy >= 0 ? { sourceHandle: 'bottom', targetHandle: 'top' } : { sourceHandle: 'top', targetHandle: 'bottom' }
}

const inset = 24
const header = 116

export function hasEndpointActions(node: LayoutNode) {
  return node.id.startsWith('net:') || node.type === 'attachment' || node.type === 'prefixBlock'
}

export function parentFirst<T extends LayoutNode>(nodes: T[]): T[] {
  const indexed = new Map(nodes.map(node => [node.id, node]))
  const visiting = new Set<string>()
  const sorted = new Map<string, T>()
  function visit(node: T) {
    if (sorted.has(node.id)) return
    if (visiting.has(node.id)) throw new Error('構成図の親子関係に循環があります。')
    visiting.add(node.id)
    const parent = node.parentId ? indexed.get(node.parentId) : undefined
    if (parent) visit(parent)
    visiting.delete(node.id)
    sorted.set(node.id, node)
  }
  nodes.forEach(visit)
  return [...sorted.values()]
}

function nodeSize(node: LayoutNode) {
  const d = node.data
  if (node.type === 'networkFunction' || node.type === 'attachment' || node.type === 'routeTableNode') {
    // 経路の状態に応じて増えるバッジと操作ボタンの余白を確保する。
    return { width: 180, height: hasEndpointActions(node) ? 190 : 164 }
  }
  const textWidth = Math.max(d?.label.length ?? 0, (d?.addressSpaceName?.length ?? 0) + (d?.cidrs[0]?.length ?? 0))
  const hasActions = hasEndpointActions(node)
  const badges = Number(!!d?.hasOverlap) + Number(!!d?.natModes.length)
  const traceBadges = node.type === 'traceHop' ? 5 : 4
  return {
    width: Math.max(248, Math.min(372, 28 + textWidth * 12)),
    // バッジが折り返しても、解析結果や操作ボタンを表示できる高さを確保する。
    height: Math.max(128, 84 + (hasActions ? 26 : 0) + Math.ceil((badges + traceBadges) / 2) * 23),
  }
}

export function fitParentBounds(nodes: LayoutNode[], geometry: Map<string, Geometry>,
  saved: Record<string, Position> = {}) {
  const fitted = new Map<string, Geometry>()
  for (const [id, placed] of geometry) fitted.set(id, { ...placed, ...saved[id] })
  for (const node of parentFirst(nodes).reverse()) {
    const child = fitted.get(node.id)
    const parent = node.parentId ? fitted.get(node.parentId) : undefined
    if (!child || !parent) continue
    child.x = Math.max(inset, child.x)
    child.y = Math.max(header, child.y)
    parent.width = Math.max(parent.width, child.x + child.width + inset)
    parent.height = Math.max(parent.height, child.y + child.height + inset)
  }
  const containers = new Set(nodes.map(node => node.parentId))
  const roots: { rect: Geometry; container: boolean }[] = []
  for (const node of nodes) {
    const rect = fitted.get(node.id)
    if (node.parentId || !rect) continue
    const container = containers.has(node.id)
    let x: number
    do {
      x = rect.x
      for (const root of roots) {
        const other = root.rect
        if ((container || root.container) && rect.y < other.y + other.height && rect.y + rect.height > other.y &&
          rect.x < other.x + other.width && rect.x + rect.width > other.x) {
          rect.x = other.x + other.width + inset
        }
      }
    } while (rect.x !== x)
    roots.push({ rect, container })
  }
  return fitted
}

export function clampChildPosition(position: Position, child: Geometry, parent: Geometry): Position {
  return {
    x: Math.max(inset, Math.min(position.x, parent.width - child.width - inset)),
    y: Math.max(header, Math.min(position.y, parent.height - child.height - inset)),
  }
}

export function visibleGraph<T extends LayoutNode>(nodes: T[], edges: TopologyEdge[], collapsed: string[]) {
  const entries = new Map(nodes.map(node => [node.id, node]))
  const folded = new Set(collapsed)
  function visibleId(id: string) {
    let visible = id
    let parent = entries.get(id)?.parentId
    while (parent) {
      if (folded.has(parent)) visible = parent
      parent = entries.get(parent)?.parentId
    }
    return visible
  }
  return {
    nodes: parentFirst(nodes).filter(node => visibleId(node.id) === node.id),
    edges: edges.flatMap(edge => {
      const source = visibleId(edge.source)
      const target = visibleId(edge.target)
      return source === target && edge.source !== edge.target ? [] : [{ ...edge, source, target }]
    }),
  }
}

export async function autoLayout(nodes: LayoutNode[], edges: TopologyEdge[], trace: boolean) {
  if (!nodes.length) return new Map<string, Geometry>()
  const graph: ElkNode = {
    id: 'astrolis-root',
    layoutOptions: {
      'elk.algorithm': 'layered',
      'elk.direction': 'RIGHT',
      'elk.hierarchyHandling': 'INCLUDE_CHILDREN',
      'elk.spacing.nodeNode': '48',
      'elk.layered.spacing.nodeNodeBetweenLayers': trace ? '190' : '148',
      'elk.layered.considerModelOrder.strategy': 'NODES_AND_EDGES',
    },
    children: [],
    edges: edges.filter(edge => edge.source !== edge.target).map(edge => ({
      id: edge.id, sources: [edge.source], targets: [edge.target],
    })),
  }
  const nested = new Map<string, ElkNode>(nodes.map(node => [node.id, {
    id: node.id, ...nodeSize(node),
  }]))
  for (const node of nodes) {
    const item = nested.get(node.id)!
    const parent = nested.get(node.parentId ?? '')
    if (parent) {
      parent.children ??= []
      parent.children.push(item)
      parent.layoutOptions = {
        'elk.padding': `[top=${header},left=${inset},bottom=${inset},right=${inset}]`,
        'elk.nodeSize.constraints': 'MINIMUM_SIZE',
        'elk.nodeSize.minimum': '(292, 150)',
      }
    } else {
      graph.children!.push(item)
    }
  }

  const result = await new ELK().layout(graph)
  const positions = new Map<string, Geometry>()
  function collect(parent: ElkNode) {
    for (const node of parent.children ?? []) {
      positions.set(node.id, { x: node.x ?? 0, y: node.y ?? 0, width: node.width!, height: node.height! })
      collect(node)
    }
  }
  collect(result)
  return fitParentBounds(nodes, positions)
}
