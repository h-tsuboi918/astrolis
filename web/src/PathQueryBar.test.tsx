import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { PathQueryBar, parseEndpoint } from './PathQueryBar'
import type { SnapshotExport } from './contracts'

afterEach(cleanup)

describe('通信経路の入力', () => {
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
      clear={vi.fn()} report={vi.fn()} busy={false} run={run} />)
    fireEvent.submit(screen.getByRole('form', { name: '通信経路の解析' }))
    expect(run).toHaveBeenCalledWith({ srcSpaceId: sourceId, srcIp: '10.0.1.25', srcPort: 50000,
      dstSpaceId: targetId, dstIp: '10.0.10.10', dstPort: 8443, protocol: 'tcp', autoResolveAlias: true })
  })
})
