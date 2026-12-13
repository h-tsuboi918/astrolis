import ELK, { type ElkNode } from 'elkjs/lib/elk.bundled.js'
import type { Position, TopologyEdge, TopologyNode } from './contracts'

type LayoutNode = Pick<TopologyNode, 'id' | 'parentId'> & { height?: number; width?: number }
export type Geometry = Position & { width: number; height: number }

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
    nodes: nodes.filter(node => visibleId(node.id) === node.id),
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
      'elk.direction': trace ? 'RIGHT' : 'DOWN',
      'elk.hierarchyHandling': 'INCLUDE_CHILDREN',
      'elk.spacing.nodeNode': '36',
      'elk.layered.spacing.nodeNodeBetweenLayers': trace ? '230' : '118',
      'elk.layered.considerModelOrder.strategy': 'NODES_AND_EDGES',
    },
    children: [],
    edges: edges.filter(edge => edge.source !== edge.target).map(edge => ({
      id: edge.id, sources: [edge.source], targets: [edge.target],
    })),
  }
  const nested = new Map<string, ElkNode>(nodes.map(node => [node.id, {
    id: node.id, width: node.width ?? 252, height: node.height ?? 142,
  }]))
  for (const node of nodes) {
    const item = nested.get(node.id)!
    const parent = nested.get(node.parentId ?? '')
    if (parent) {
      parent.children ??= []
      parent.children.push(item)
      parent.layoutOptions = {
        'elk.padding': '[top=144,left=20,bottom=20,right=20]',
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
      positions.set(node.id, { x: node.x ?? 0, y: node.y ?? 0, width: node.width ?? 252, height: node.height ?? 142 })
      collect(node)
    }
  }
  collect(result)
  return positions
}
