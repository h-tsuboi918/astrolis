import { describe, expect, it } from 'vitest'
import { autoLayout, chooseEdgeHandles, clampChildPosition, fitParentBounds, visibleGraph, type Geometry } from './layout'

describe('接続位置の選択', () => {
  const source = { x: 0, y: 0, width: 100, height: 100 }
  it.each([
    [200, 0, false, 'right', 'left'],
    [-200, 0, false, 'left', 'right'],
    [0, 200, false, 'bottom', 'top'],
    [0, -200, false, 'top', 'bottom'],
    [-200, 0, true, 'right', 'left'],
  ])('相対位置 (%i, %i)、経路ビュー %s', (x, y, trace, sourceHandle, targetHandle) => {
    expect(chooseEdgeHandles(source, { ...source, x, y }, trace)).toEqual({ sourceHandle, targetHandle })
  })
  it('アイコンの中心高さを使う', () => {
    expect(chooseEdgeHandles({ ...source, height: 300, icon: true }, { ...source, x: 100 }, false))
      .toEqual({ sourceHandle: 'right', targetHandle: 'left' })
  })
})

const nodes = [
  { id: '孫', parentId: '子' },
  { id: '子', parentId: '親' },
  { id: '別の子', parentId: '親' },
  { id: '親' },
]

function expectContainment(positions: Map<string, Geometry>) {
  for (const node of nodes) {
    if (!node.parentId) continue
    const child = positions.get(node.id)!
    const parent = positions.get(node.parentId)!
    expect(child.x).toBeGreaterThanOrEqual(24)
    expect(child.y).toBeGreaterThanOrEqual(116)
    expect(child.x + child.width + 24).toBeLessThanOrEqual(parent.width)
    expect(child.y + child.height + 24).toBeLessThanOrEqual(parent.height)
  }
}

describe('構成図の親子レイアウト', () => {
  it('すべての祖先を子孫より先に並べる', () => {
    const ids = visibleGraph(nodes, [], []).nodes.map(node => node.id)
    for (const node of nodes) {
      if (node.parentId) expect(ids.indexOf(node.parentId)).toBeLessThan(ids.indexOf(node.id))
    }
  })

  it('ELK の配置結果が子孫を余白付きで包含する', async () => {
    expectContainment(await autoLayout(nodes, [], false))
  })

  it('保存座標を適用した後にヘッダーを避けて孫から順に親を拡張する', async () => {
    const automatic = await autoLayout(nodes, [], false)
    const child = automatic.get('子')!
    const placed = fitParentBounds(nodes, automatic, { 孫: { x: 1500, y: 1800 }, 子: { x: -80, y: 5 } })
    expect(placed.get('孫')).toMatchObject({ x: 1500, y: 1800 })
    expect(placed.get('子')).toMatchObject({ x: 24, y: 116 })
    expect(placed.get('子')!.width).toBeGreaterThan(child.width)
    expectContainment(placed)
  })

  it('親の拡張後に重なったルートを分離し、子の相対座標を保つ', () => {
    const hierarchy = [
      { id: '東京データセンター' }, { id: '東京の範囲', parentId: '東京データセンター' },
      { id: 'AWS 開発' }, { id: '開発の範囲', parentId: 'AWS 開発' },
    ]
    const positions = new Map(hierarchy.map((node, i) => [node.id, {
      x: [0, 100, 320, 24][i], y: node.parentId ? 116 : 0, width: 248, height: 150,
    }]))
    const placed = fitParentBounds(hierarchy, positions)
    const tokyo = placed.get('東京データセンター')!
    expect(placed.get('AWS 開発')!.x).toBeGreaterThanOrEqual(tokyo.x + tokyo.width)
    expect(placed.get('開発の範囲')).toEqual(positions.get('開発の範囲'))
  })

  it.each([false, true])('リンクを左から右へ配置する（経路ビュー: %s）', async trace => {
    const path = [{ id: '始点' }, { id: '終点' }]
    const edges = [{ id: '接続', source: '始点', target: '終点', label: '', data: { edgeKind: 'trace' } }]
    const positions = await autoLayout(path, edges, trace)
    const source = positions.get('始点')!
    expect(positions.get('終点')!.x).toBeGreaterThan(source.x + source.width)
  })

  it('アイコンを含む親子を包含し、ドラッグ時も枠内に収める', async () => {
    const hierarchy = [
      { id: '親', type: 'networkGroup' as const },
      { id: '機能', parentId: '親', type: 'networkFunction' as const },
      { id: '境界', parentId: '親', type: 'attachment' as const },
      { id: '経路表', parentId: '親', type: 'routeTableNode' as const },
    ]
    const placed = await autoLayout(hierarchy, [], false)
    const parent = placed.get('親')!
    for (const node of hierarchy.slice(1)) {
      const child = placed.get(node.id)!
      expect(child.width).toBe(180)
      expect(child.x + child.width + 24).toBeLessThanOrEqual(parent.width)
      expect(child.y + child.height + 24).toBeLessThanOrEqual(parent.height)
      const clamped = clampChildPosition({ x: 9999, y: 9999 }, child, parent)
      expect(clamped.x + child.width + 24).toBeLessThanOrEqual(parent.width)
      expect(clamped.y + child.height + 24).toBeLessThanOrEqual(parent.height)
    }
  })

  it('ドラッグ座標をヘッダーより下と右端の余白内に制限する', () => {
    const child = { x: 24, y: 116, width: 248, height: 128 }
    const parent = { x: 0, y: 0, width: 500, height: 400 }
    expect(clampChildPosition({ x: 900, y: 0 }, child, parent)).toEqual({ x: 228, y: 116 })
  })
})
