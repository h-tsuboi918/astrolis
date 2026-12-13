import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { buildTraceQuery, defaultTraceSettings, emptyEndpoint, PathQueryBar, parseEndpoint } from './PathQueryBar'
import type { SnapshotExport } from './contracts'

afterEach(cleanup)

describe('通信経路の入力', () => {
  it('選択した空間の登録済みIPと空のサブネットの代表IPを候補に表示する', () => {
    const snapshot: SnapshotExport = {
      document: { apiVersion: 'astrolis.io/v1alpha1', kind: 'NetworkSnapshot', metadata: { name: '構成' }, spec: {
        addressSpaces: [{ logicalKey: 'aws', name: 'AWS' }, { logicalKey: 'other', name: '別空間' }],
        prefixes: [
          { logicalKey: 'app-a', addressSpaceRef: 'aws', cidr: '10.0.10.0/24', role: 'subnet', status: 'active' },
          { logicalKey: 'app-b', addressSpaceRef: 'aws', cidr: '10.0.20.0/24', role: 'subnet', status: 'active' },
          { logicalKey: 'other', addressSpaceRef: 'other', cidr: '10.1.0.0/24', role: 'subnet', status: 'active' },
        ],
        ipAddresses: [{ logicalKey: 'aws-app-server', addressSpaceRef: 'aws', prefixRef: 'app-a', address: '10.0.10.10', status: 'active' }],
      } }, resourceIds: { addressSpaces: { aws: 'aws-id', other: 'other-id' } },
    }
    render(<PathQueryBar snapshot={snapshot} from={{ spaceId: 'aws-id', address: '' }} to={{ spaceId: 'aws-id', address: '' }}
      setFrom={vi.fn()} setTo={vi.fn()} clear={vi.fn()} settings={defaultTraceSettings} setSettings={vi.fn()} busy={false} submit={vi.fn()} />)
    for (const label of ['From', 'To']) {
      const input = screen.getByLabelText(`${label} の IP アドレス`) as HTMLInputElement
      const options = Array.from(input.list!.options)
      expect(options.map(option => [option.value, option.textContent])).toEqual([
        ['10.0.10.10', 'aws-app-server (10.0.10.0/24)'],
        ['10.0.20.1', 'app-b (10.0.20.0/24)'],
      ])
    }
  })

  it('IPv6 とポートを区別する', () => {
    expect(parseEndpoint('2001:db8::25')).toEqual({ ip: '2001:db8::25' })
    expect(parseEndpoint('[2001:db8::25]:443')).toEqual({ ip: '2001:db8::25', port: 443 })
    expect(() => parseEndpoint('10.0.1.25:65536')).toThrow('65535')
  })

  it('表示名や論理キーではなく空間 ID を送り、宛先に入力したポートを優先する', () => {
    const sourceId = 'b822ff82-f87b-40c1-9ba9-559c57f98ea1'
    const targetId = '39738d9f-2b9f-497a-bf9a-cfb2e51af9c3'
    const snapshot: SnapshotExport = {
      document: { apiVersion: 'astrolis.io/v1alpha1', kind: 'NetworkSnapshot', metadata: { name: '構成' }, spec: {
        addressSpaces: [{ logicalKey: 'from', name: '送信元' }, { logicalKey: 'to', name: '宛先' }],
      } },
      resourceIds: { addressSpaces: { from: sourceId, to: targetId } },
    }
    const run = vi.fn()
    render(<PathQueryBar snapshot={snapshot} from={{ spaceId: sourceId, address: '10.0.1.25:50000' }}
      to={{ spaceId: targetId, address: '10.0.10.10:8443' }} setFrom={vi.fn()} setTo={vi.fn()}
      clear={vi.fn()} settings={defaultTraceSettings} setSettings={vi.fn()} busy={false}
      submit={(from, to, settings) => run(buildTraceQuery(from, to, settings))} />)
    fireEvent.submit(screen.getByRole('form', { name: '通信経路の解析' }))
    expect(run).toHaveBeenCalledWith({ srcSpaceId: sourceId, srcIp: '10.0.1.25', srcPort: 50000,
      dstSpaceId: targetId, dstIp: '10.0.10.10', dstPort: 8443, protocol: 'tcp', autoResolveAlias: true })
  })

  it('代表経路を選ぶだけで、その経路を既定の設定で解析する', () => {
    const snapshot: SnapshotExport = {
      document: { apiVersion: 'astrolis.io/v1alpha1', kind: 'NetworkSnapshot', metadata: { name: '構成' }, spec: {
        addressSpaces: [{ logicalKey: 'onprem-prod', name: '東京 DC' }, { logicalKey: 'aws-prod', name: 'AWS 本番' }],
      } },
      resourceIds: { addressSpaces: { 'onprem-prod': 'source-id', 'aws-prod': 'target-id' } },
    }
    const run = vi.fn()
    render(<PathQueryBar snapshot={snapshot} from={emptyEndpoint} to={emptyEndpoint} setFrom={vi.fn()} setTo={vi.fn()}
      clear={vi.fn()} settings={{ protocol: 'udp', port: '0' }} setSettings={vi.fn()} busy={false}
      submit={(from, to, settings) => run(buildTraceQuery(from, to, settings))} />)
    fireEvent.change(screen.getByRole('combobox', { name: '代表経路' }), { target: { value: '0' } })
    expect(run).toHaveBeenCalledExactlyOnceWith({ srcSpaceId: 'source-id', srcIp: '10.0.1.25', srcPort: undefined,
      dstSpaceId: 'target-id', dstIp: '10.0.10.10', dstPort: 443, protocol: 'tcp', autoResolveAlias: true })
  })
})
