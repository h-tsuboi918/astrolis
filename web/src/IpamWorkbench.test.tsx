import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { createApi } from './api'
import type { SnapshotExport } from './contracts'
import { Explorer } from './Explorer'
import { IpamWorkbench } from './IpamWorkbench'

const snapshot: SnapshotExport = {
  document: {
    apiVersion: 'astrolis.io/v1alpha1', kind: 'NetworkSnapshot', metadata: { name: '構成' },
    spec: {
      addressSpaces: [{ logicalKey: 'prod', name: '本番' }, { logicalKey: 'dev', name: '開発' }],
      prefixes: [
        { logicalKey: 'app', addressSpaceRef: 'prod', parentRef: 'root', cidr: '10.0.0.0/26', role: 'subnet', status: 'active' },
        { logicalKey: 'root', addressSpaceRef: 'prod', cidr: '10.0.0.0/24', role: 'container', status: 'active' },
        { logicalKey: 'dev', addressSpaceRef: 'dev', cidr: '10.0.0.0/25', role: 'subnet', status: 'planned' },
        { logicalKey: 'v6-a', addressSpaceRef: 'prod', cidr: '2001:db8::/64', role: 'subnet', status: 'active' },
        { logicalKey: 'v6-b', addressSpaceRef: 'dev', cidr: '2001:db8::/64', role: 'subnet', status: 'active' },
      ],
      ipAddresses: [
        { logicalKey: 'host-a', addressSpaceRef: 'prod', prefixRef: 'app', address: '10.0.0.1', status: 'active' },
        { logicalKey: 'host-b', addressSpaceRef: 'dev', prefixRef: 'dev', address: '10.0.0.2', status: 'reserved' },
      ],
      natPolicies: [{ logicalKey: 'nat', name: '空間間変換', rules: [
        { logicalKey: 'translate', priority: 1, mode: 'static_prefix', matchSrcSpaceRef: 'prod', matchSrcCidr: '10.0.0.0/24' },
      ] }],
    },
  },
  resourceIds: { addressSpaces: { prod: 'space-prod', dev: 'space-dev' }, prefixes: { root: 'prefix-root' },
    ipAddresses: { 'host-a': 'ip-a' } },
}

beforeEach(() => {
  const prototype = HTMLDialogElement.prototype
  prototype.showModal = function () { this.open = true }
  prototype.close = function () { this.open = false }
})
afterEach(() => {
  cleanup()
  Reflect.deleteProperty(HTMLDialogElement.prototype, 'showModal')
  Reflect.deleteProperty(HTMLDialogElement.prototype, 'close')
  vi.unstubAllGlobals()
})

function setup(immutable = false) {
  const api = { ...createApi().snapshot('workspace', 'snapshot'), saveResource: vi.fn().mockResolvedValue({}) }
  const refresh = vi.fn()
  const edit = vi.fn()
  render(<IpamWorkbench snapshot={snapshot} api={api} immutable={immutable} refresh={refresh} edit={edit} endpoint={vi.fn()} />)
  return { api, refresh, edit }
}

it('親の次に子を字下げして表示し、利用率を表示する', () => {
  const { edit } = setup()
  const rows = screen.getAllByRole('row')
  expect(within(rows[1]).getByRole('rowheader').textContent).toBe('10.0.0.0/24')
  expect(within(rows[2]).getByRole('rowheader').style.paddingInlineStart).toBe('1.65rem')
  expect(within(rows[1]).getByRole('progressbar').getAttribute('value')).toBe('25')
  expect(within(rows[1]).getByText('64 / 256 アドレス · 子 1 件')).toBeDefined()
  expect(within(rows[2]).getByText('1 / 62 ホスト')).toBeDefined()
  fireEvent.click(within(rows[1]).getByRole('button', { name: '編集' }))
  expect(edit).toHaveBeenCalledWith(expect.objectContaining({ group: 'prefixes', id: 'prefix-root' }))
  fireEvent.click(screen.getByRole('button', { name: '本番' }))
  fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'app' } })
  expect(screen.getAllByRole('row')).toHaveLength(2)
  expect(screen.getByRole('rowheader').textContent).toBe('10.0.0.0/26')
})

it('空き CIDR 候補を選択し、親に紐づくプレフィックスを登録する', async () => {
  const { api, refresh } = setup()
  const row = screen.getByRole('rowheader', { name: '10.0.0.0/24' }).closest('tr')!
  fireEvent.click(within(row).getByRole('button', { name: '空き CIDR' }))
  const dialog = within(screen.getByRole('dialog'))
  fireEvent.change(dialog.getByLabelText('希望プレフィックス長'), { target: { value: '26' } })
  expect(dialog.queryByRole('button', { name: '10.0.0.0/26' })).toBeNull()
  fireEvent.click(dialog.getByRole('button', { name: '10.0.0.64/26' }))
  fireEvent.change(dialog.getByLabelText('論理キー'), { target: { value: 'app-next' } })
  fireEvent.change(dialog.getByLabelText('ステータス'), { target: { value: 'planned' } })
  fireEvent.click(dialog.getByRole('button', { name: '登録する' }))
  await waitFor(() => expect(refresh).toHaveBeenCalledOnce())
  expect(api.saveResource).toHaveBeenCalledWith('prefixes', {
    logicalKey: 'app-next', cidr: '10.0.0.64/26', addressSpaceRef: 'prod', parentRef: 'root', role: 'subnet', status: 'planned',
  })
})

it('台帳で所属プレフィックスを選ぶと空き IP が提案され、登録できる', async () => {
  const { api, refresh, edit } = setup()
  fireEvent.click(screen.getByRole('tab', { name: 'IP アドレス台帳' }))
  fireEvent.change(screen.getByLabelText('プレフィックスフィルタ'), { target: { value: 'app' } })
  expect(screen.queryByText('host-b')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '編集' }))
  expect(edit).toHaveBeenCalledWith(expect.objectContaining({ group: 'ipAddresses', id: 'ip-a' }))
  fireEvent.click(screen.getByRole('button', { name: 'IP を割当' }))
  const dialog = within(screen.getByRole('dialog'))
  expect((dialog.getByLabelText('提案 IP アドレス') as HTMLInputElement).value).toBe('10.0.0.2')
  fireEvent.change(dialog.getByLabelText('アドレス空間'), { target: { value: 'dev' } })
  fireEvent.change(dialog.getByLabelText('所属プレフィックス'), { target: { value: 'dev' } })
  expect((dialog.getByLabelText('提案 IP アドレス') as HTMLInputElement).value).toBe('10.0.0.1')
  fireEvent.change(dialog.getByLabelText('論理キー'), { target: { value: 'host-next' } })
  fireEvent.click(dialog.getByRole('button', { name: '登録する' }))
  await waitFor(() => expect(refresh).toHaveBeenCalledOnce())
  expect(api.saveResource).toHaveBeenCalledWith('ipAddresses', {
    logicalKey: 'host-next', address: '10.0.0.1', addressSpaceRef: 'dev', prefixRef: 'dev', status: 'active',
  })
})

it('重複ペアの NAT ルールと未解決の IPv6 を表示する', () => {
  setup(true)
  expect(screen.queryByRole('button', { name: 'IP 割当' })).toBeNull()
  fireEvent.click(screen.getByRole('tab', { name: '重複・NAT 解決状況' }))
  expect(screen.getAllByText('NAT 変換あり')).toHaveLength(2)
  expect(screen.getAllByText('nat / translate')).toHaveLength(2)
  const unresolved = screen.getByText('未解決').closest('tr')!
  expect(within(unresolved).getAllByText('2001:db8::/64')).toHaveLength(2)
})

it('アドレス管理を台帳で開き、グラフに切り替え、台帳の IP から経路を解析する', async () => {
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
  const api = { ...createApi().snapshot('workspace', 'snapshot'), document: vi.fn().mockResolvedValue(snapshot),
    view: vi.fn().mockImplementation(async viewKind => ({ viewKind, nodes: [], edges: [], collapsedNodes: [],
      summary: { addressSpaceCount: 2, overlapPairCount: 3, natRuleCount: 1, isolatedAttachmentCount: 0 } })),
    trace: vi.fn().mockResolvedValue({ status: 'reachable', summary: '到達しました。', forwardHops: { root: null },
      returnPath: { status: 'reachable', symmetric: true, summary: '' }, highlightEdgeIds: [], highlightNodeIds: [] }),
  }
  render(<Explorer api={api} immutable tools={null} />)
  fireEvent.click(screen.getByRole('tab', { name: 'アドレス管理' }))
  expect(await screen.findByRole('table', { name: 'プレフィックス階層' })).toBeDefined()
  fireEvent.click(screen.getByRole('button', { name: 'グラフ表示' }))
  await waitFor(() => expect(api.view).toHaveBeenCalledWith('ipam', expect.any(AbortSignal)))
  expect(screen.queryByRole('table')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '台帳表示' }))
  fireEvent.click(screen.getByRole('tab', { name: 'IP アドレス台帳' }))
  const first = screen.getByRole('rowheader', { name: '10.0.0.1' }).closest('tr')!
  const second = screen.getByRole('rowheader', { name: '10.0.0.2' }).closest('tr')!
  fireEvent.click(within(first).getByRole('button', { name: 'From に設定' }))
  expect(api.trace).not.toHaveBeenCalled()
  fireEvent.click(within(second).getByRole('button', { name: 'To に設定' }))
  expect(api.trace).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
    srcSpaceId: 'space-prod', srcIp: '10.0.0.1', dstSpaceId: 'space-dev', dstIp: '10.0.0.2',
  }), expect.any(AbortSignal))
  expect(await screen.findByText('到達しました。')).toBeDefined()
})
