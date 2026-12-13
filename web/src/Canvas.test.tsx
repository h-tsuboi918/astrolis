import { render, cleanup } from '@testing-library/react'
import { ReactFlowProvider } from '@xyflow/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ComponentProps } from 'react'
import { NetworkNode } from './Canvas'

afterEach(cleanup)

describe('構成図のノード表示', () => {
  it.each([
    ['networkFunction', 'transit_hub', true], ['networkFunction', 'firewall', true],
    ['networkFunction', 'nat_gateway', true], ['networkFunction', 'vpn_gateway', true],
    ['networkFunction', 'service_endpoint', true], ['networkFunction', 'router', true],
    ['attachment', 'nat_attachment', true], ['attachment', 'router_interface', true],
    ['routeTableNode', '', true], ['cloudAccount', '', false],
    ['networkGroup', '', false], ['prefixBlock', '', false], ['traceHop', '', false],
  ])('%s / %s のアイコン表示: %s', (type, resourceKind, icon) => {
    const props = {
      id: '対象', type: 'topology', selected: false, dragging: false, draggable: true,
      selectable: true, deletable: true, isConnectable: true, zIndex: 0, positionAbsoluteX: 0, positionAbsoluteY: 0,
      data: { node: { id: '対象', type, data: { label: '対象', resourceKind, natModes: [], cidrs: [], overlapSpaces: [] } },
        focused: false, blocked: false, uncertain: false, hops: [], folded: false, canFold: false,
        container: false, dimmed: false, select: vi.fn(), toggle: vi.fn() },
    } as unknown as ComponentProps<typeof NetworkNode>
    const { container } = render(<ReactFlowProvider><NetworkNode {...props} /></ReactFlowProvider>)
    const node = container.querySelector('.graph-node')!
    expect(node.classList.contains('is-icon')).toBe(icon)
    expect(!!node.querySelector('.icon-medal svg[viewBox="0 0 24 24"]')).toBe(icon)
  })
})
