import type { Hop, PacketState, SnapshotExport, TraceStatus } from './contracts'

export const verdicts: Record<TraceStatus, string> = {
  reachable: '通信可能',
  unreachable: '到達不能',
  indeterminate: '判定不能',
}

export function spaceNames(snapshot: SnapshotExport) {
  return Object.fromEntries((snapshot.document.spec.addressSpaces ?? []).map(space =>
    [snapshot.resourceIds.addressSpaces?.[space.logicalKey], space.name]))
}

export function packetAddress(ip: string, port?: number) {
  if (!port) return ip
  return `${ip.includes(':') && !ip.includes('/') ? '[' + ip + ']' : ip}:${port}`
}

export function packetLabel(state: PacketState, names: Record<string, string>) {
  return `Src: ${names[state.srcSpaceId] ?? state.srcSpaceId} ${packetAddress(state.srcPrefix, state.srcPort)} → Dst: ${names[state.dstSpaceId] ?? state.dstSpaceId} ${packetAddress(state.dstIp, state.dstPort)}`
}

export function traceRows(root: Hop | null) {
  const rows: { id: string; parent?: string; hop: Hop }[] = []
  function visit(hop: Hop, id: string, parent?: string) {
    rows.push({ id, parent, hop })
    hop.children.forEach((child, index) => visit(child, `${id}.${index + 1}`, id))
  }
  if (root) visit(root, '1')
  return rows
}

export function traceEdgeLabel(parent: Hop, hop: Hop) {
  if (parent.natTranslated || parent.translationSummary) {
    const before = parent.inputState
    const after = parent.state
    const src = before.srcPrefix !== after.srcPrefix || before.srcPort !== after.srcPort || before.srcSpaceId !== after.srcSpaceId
    const dst = before.dstIp !== after.dstIp || before.dstPort !== after.dstPort || before.dstSpaceId !== after.dstSpaceId
    return src && dst ? 'Twice NAT' : src ? 'SNAT' : dst ? 'DNAT' : 'NAT 変換'
  }
  return hop.status === 'unreachable' ? '遮断' : '転送'
}
