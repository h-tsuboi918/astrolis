import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { createApi } from './api'
import type { SnapshotExport, TopologyNode, TopologyView, TraceResult } from './contracts'
import { Explorer } from './Explorer'
import { traceEdgeLabel } from './trace'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

it('キャンバスで From と To が揃うと解析し、経路の祖先を減光せずに結果を表示する', async () => {
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    unobserve() {}
    disconnect() {}
  })

  const spaces = [
    { logicalKey: 'aws-prod', name: 'AWS 本番', address: '10.0.10.10' },
    { logicalKey: 'onprem-prod', name: '東京 DC', address: '10.0.1.25' },
  ]
  const snapshot: SnapshotExport = {
    document: { apiVersion: 'astrolis.io/v1alpha1', kind: 'NetworkSnapshot', metadata: { name: '構成' },
      spec: { addressSpaces: spaces } },
    resourceIds: { addressSpaces: Object.fromEntries(spaces.map(space => [space.logicalKey, space.logicalKey])) },
  }
  const nodes: TopologyNode[] = spaces.map(({ logicalKey, name, address }) => ({
    id: 'net:' + logicalKey, type: 'networkGroup', position: { x: 0, y: 0 }, pinned: false, collapsed: false,
    data: {
      label: name, logicalKey, resourceId: logicalKey, resourceKind: 'network', addressSpaceId: logicalKey,
      addressSpaceKey: logicalKey, addressSpaceName: name, sampleIp: address,
      cidrs: [], hasOverlap: false, overlapSpaces: [], propagatedRouteTableKeys: [],
      natModes: [], natRuleSummaries: [], routeAdvertisements: [], isolated: false,
    },
  }))
  const account = { ...nodes[0], id: 'acct:aws', type: 'cloudAccount' as const,
    data: { ...nodes[0].data, label: 'AWS アカウント' } }
  nodes[0].parentId = account.id
  nodes.push(account)
  const view: TopologyView = {
    viewKind: 'logical', nodes, edges: [], collapsedNodes: [],
    summary: { addressSpaceCount: 2, overlapPairCount: 0, natRuleCount: 0, isolatedAttachmentCount: 0 },
  }
  const inputState = { srcSpaceId: 'aws-prod', srcPrefix: '10.0.10.10', dstSpaceId: 'onprem-prod',
    dstIp: '10.0.1.25', protocol: 'udp' as const }
  const translatedState = { ...inputState, srcPrefix: '172.20.1.25' }
  const child = { hopIndex: 1, nodeId: nodes[1].id, nodeLabel: '東京 DC', nodeKind: 'network',
    inputState: translatedState, state: translatedState, natTranslated: false, status: 'indeterminate' as const,
    reason: '', children: [] }
  const root = { hopIndex: 0, nodeId: nodes[0].id, nodeLabel: 'AWS 本番', nodeKind: 'network',
    inputState, state: translatedState, natTranslated: true, translationSummary: '送信元を変換',
    status: 'indeterminate' as const, reason: '', children: [child] }
  const result: TraceResult = {
    status: 'indeterminate', summary: '経路の情報が不足しています。',
    forwardHops: { root }, returnPath: { status: 'indeterminate', summary: '', symmetric: false },
    highlightNodeIds: [nodes[0].id], highlightEdgeIds: [], indeterminateAtNodeIds: [],
  }
  const trace = vi.fn().mockResolvedValue(result)
  const api = { ...createApi().snapshot('workspace', 'snapshot'), document: vi.fn().mockResolvedValue(snapshot),
    view: vi.fn().mockResolvedValue(view), trace }
  render(<Explorer api={api} immutable tools={null} />)

  fireEvent.change(await screen.findByLabelText('プロトコル'), { target: { value: 'udp' } })
  fireEvent.change(screen.getByLabelText('宛先ポート'), { target: { value: '0' } })
  const source = (await screen.findByTitle('AWS 本番')).closest('.graph-node') as HTMLElement
  const target = screen.getByTitle('東京 DC').closest('.graph-node') as HTMLElement
  fireEvent.click(within(source).getByText('From に設定'))
  expect(trace).not.toHaveBeenCalled()
  fireEvent.click(within(target).getByText('To に設定'))

  expect(trace).toHaveBeenCalledExactlyOnceWith({
    srcSpaceId: 'aws-prod', srcIp: '10.0.10.10', srcPort: undefined,
    dstSpaceId: 'onprem-prod', dstIp: '10.0.1.25', dstPort: 0, protocol: 'udp', autoResolveAlias: true,
  }, expect.any(AbortSignal))
  expect(await screen.findByText(result.summary)).toBeDefined()
  const inspector = screen.getByLabelText('インスペクタ')
  expect(within(inspector).queryByText('IP 変換を試す')).toBeNull()
  expect(inspector.querySelector('.inspector-section')?.textContent).toContain(result.summary)
  const parent = screen.getByTitle('AWS アカウント').closest('.graph-node')!
  expect(parent.classList.contains('is-container')).toBe(true)
  expect(parent.classList.contains('dimmed')).toBe(false)
  expect(parent.classList.contains('container-dimmed')).toBe(false)
  expect(screen.getByTitle('東京 DC').closest('.graph-node')!.classList.contains('dimmed')).toBe(true)
  expect(source.classList.contains('has-translation')).toBe(true)
  fireEvent.click(screen.getByRole('tab', { name: '経路トレース' }))
  expect(traceEdgeLabel(root, child)).toBe('SNAT')
  expect(traceEdgeLabel(child, child)).toBe('転送')
  expect((await screen.findAllByText('Src: 172.20.1.25')).length).toBeGreaterThan(0)
  fireEvent.click(within(inspector).getByRole('button', { name: '構成詳細' }))
  expect(within(inspector).getByText('IP 変換を試す')).toBeDefined()
})
