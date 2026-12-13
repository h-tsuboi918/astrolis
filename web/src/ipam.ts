import type { IPAddress, NatPoolMember, PrefixSpec, SnapshotExport } from './contracts'

interface Interval { network: bigint; broadcast: bigint }
interface Cidr extends Interval { family: 4 | 6; prefixLen: number; total: bigint }

function ipv4(ip: string): bigint | null {
  const parts = ip.split('.')
  if (parts.length !== 4 || parts.some(part => !/^(0|[1-9][0-9]{0,2})$/.test(part) || Number(part) > 255)) return null
  return parts.reduce((value, part) => (value << 8n) | BigInt(part), 0n)
}

function parseIp(ip: string): { family: 4 | 6; value: bigint } | null {
  if (ip !== ip.trim()) return null
  if (!ip.includes(':')) {
    const value = ipv4(ip)
    return value === null ? null : { family: 4, value }
  }
  if (ip.includes('.')) {
    const split = ip.lastIndexOf(':') + 1
    const value = ipv4(ip.slice(split))
    if (value === null) return null
    ip = ip.slice(0, split) + (value >> 16n).toString(16) + ':' + (value & 65535n).toString(16)
  }
  const [left, right, extra] = ip.split('::')
  if (extra !== undefined) return null
  const before = left ? left.split(':') : []
  const after = right ? right.split(':') : []
  const missing = 8 - before.length - after.length
  if (right === undefined ? missing !== 0 : missing < 1) return null
  const parts = [...before, ...Array<string>(missing).fill('0'), ...after]
  if (parts.some(part => !/^[0-9a-f]{1,4}$/i.test(part))) return null
  return { family: 6, value: parts.reduce((value, part) => (value << 16n) | BigInt('0x' + part), 0n) }
}

export function parseCidr(cidr: string): Cidr | null {
  const [ip, length, extra] = cidr.split('/')
  if (extra !== undefined || length === undefined || !/^(0|[1-9][0-9]{0,2})$/.test(length) || length !== length.trim()) return null
  const parsed = parseIp(ip)
  if (!parsed) return null
  const prefixLen = Number(length)
  const bits = parsed.family === 4 ? 32 : 128
  if (prefixLen > bits) return null
  const total = 1n << BigInt(bits - prefixLen)
  const network = parsed.value / total * total
  return { family: parsed.family, network, broadcast: network + total - 1n, prefixLen, total }
}

function formatIp(value: bigint, family: 4 | 6): string {
  if (family === 4) return [24n, 16n, 8n, 0n].map(shift => String((value >> shift) & 255n)).join('.')
  const parts = Array.from({ length: 8 }, (_, index) => ((value >> BigInt((7 - index) * 16)) & 65535n).toString(16))
  let start = 0
  let length = 1
  for (let i = 0; i < parts.length;) {
    const from = i
    while (parts[i] === '0') i++
    if (i - from > length) {
      start = from
      length = i - from
    }
    if (i === from) i++
  }
  return length === 1 ? parts.join(':') : parts.slice(0, start).join(':') + '::' + parts.slice(start + length).join(':')
}

function overlaps(a: Cidr, b: Cidr): boolean {
  return a.family === b.family && a.network <= b.broadcast && b.network <= a.broadcast
}

export function cidrOverlaps(a: string, b: string): boolean {
  const first = parseCidr(a), second = parseCidr(b)
  return !!first && !!second && overlaps(first, second)
}

export function cidrContains(outer: string, inner: string): boolean {
  const a = parseCidr(outer), b = parseCidr(inner)
  return !!a && !!b && a.family === b.family && a.network <= b.network && b.broadcast <= a.broadcast
}

export function ipInCidr(ip: string, cidr: string): boolean {
  const address = parseIp(ip), block = parseCidr(cidr)
  return !!address && !!block && address.family === block.family && block.network <= address.value && address.value <= block.broadcast
}

function mergeIntervals(intervals: Interval[]): Interval[] {
  const merged: Interval[] = []
  intervals.sort((a, b) => a.network < b.network ? -1 : a.network > b.network ? 1 : 0)
  for (const interval of intervals) {
    const last = merged.at(-1)
    if (!last || last.broadcast + 1n < interval.network) merged.push({ ...interval })
    else if (last.broadcast < interval.broadcast) last.broadcast = interval.broadcast
  }
  return merged
}

export function calculatePrefixUtilization(prefix: PrefixSpec, allPrefixes: PrefixSpec[], allIps: IPAddress[]) {
  const block = parseCidr(prefix.cidr)
  const descendants = new Set([prefix.logicalKey])
  const peers = allPrefixes.filter(item => item.addressSpaceRef === prefix.addressSpaceRef && item.logicalKey !== prefix.logicalKey)
  if (block) {
    for (const item of peers) {
      const child = parseCidr(item.cidr)
      if (child && child.prefixLen > block.prefixLen && cidrContains(prefix.cidr, item.cidr)) descendants.add(item.logicalKey)
    }
  }
  let previousSize: number
  do {
    previousSize = descendants.size
    for (const item of peers) {
      if (item.parentRef && descendants.has(item.parentRef)) descendants.add(item.logicalKey)
    }
  } while (descendants.size !== previousSize)

  const children = peers.filter(item => descendants.has(item.logicalKey))
  const ipCount = allIps.filter(ip => ip.addressSpaceRef === prefix.addressSpaceRef &&
    (ip.prefixRef ? descendants.has(ip.prefixRef) : ipInCidr(ip.address, prefix.cidr))).length
  const kind = children.length ? 'children' : 'ips'
  const total = block ? block.total - (kind === 'ips' && block.family === 4 && block.prefixLen < 31 ? 2n : 0n) : 0n
  const used = kind === 'ips' ? BigInt(ipCount) : mergeIntervals(children.flatMap(item => {
    const child = parseCidr(item.cidr)
    if (!block || !child || !overlaps(block, child)) return []
    return [{
      network: child.network < block.network ? block.network : child.network,
      broadcast: child.broadcast > block.broadcast ? block.broadcast : child.broadcast,
    }]
  })).reduce((sum, interval) => sum + interval.broadcast - interval.network + 1n, 0n)

  return {
    percent: total ? Number(used) / Number(total) * 100 : 0,
    usedLabel: `${used} / ${total} ${kind === 'ips' ? 'ホスト' : 'アドレス'}`,
    kind, childCount: children.length, ipCount,
  }
}

export function findAvailableSubnets(parentCidr: string, childCidrs: string[], targetPrefixLen: number, limit = 8): string[] {
  const parent = parseCidr(parentCidr)
  if (!parent || !Number.isInteger(targetPrefixLen) || !Number.isSafeInteger(limit) || limit < 1 ||
    targetPrefixLen < parent.prefixLen || targetPrefixLen > (parent.family === 4 ? 32 : 128)) return []
  const size = parent.total >> BigInt(targetPrefixLen - parent.prefixLen)
  const occupied = mergeIntervals(childCidrs.flatMap(cidr => {
    const child = parseCidr(cidr)
    return child && overlaps(parent, child) ? [child] : []
  }))
  const candidates: string[] = []
  let index = 0
  let network = parent.network
  while (network <= parent.broadcast && candidates.length < limit) {
    const interval = occupied[index]
    if (interval && interval.broadcast < network) index++
    else if (interval && interval.network < network + size) {
      // 占有区間の末尾を含むブロックの次まで進める。
      network = (interval.broadcast / size + 1n) * size
      index++
    } else {
      candidates.push(`${formatIp(network, parent.family)}/${targetPrefixLen}`)
      network += size
    }
  }
  return candidates
}

export function suggestNextAvailableIp(prefixCidr: string, usedIps: string[]): string | null {
  const block = parseCidr(prefixCidr)
  if (!block) return null
  const reserved = block.family === 4 && block.prefixLen < 31 ? 1n : 0n
  const used = new Set(usedIps.flatMap(address => {
    const ip = parseIp(address)
    return ip?.family === block.family ? [ip.value] : []
  }))
  let address = block.network + reserved
  const last = block.broadcast - reserved
  while (address <= last && used.has(address)) address++
  return address <= last ? formatIp(address, block.family) : null
}

function poolMemberOverlaps(member: NatPoolMember, block: Cidr): boolean {
  if (member.memberCidr) {
    const cidr = parseCidr(member.memberCidr)
    return !!cidr && overlaps(cidr, block)
  }
  const first = parseIp(member.startIp ?? '')
  const last = parseIp(member.endIp ?? member.startIp ?? '')
  return !!first && !!last && first.family === block.family && last.family === block.family &&
    first.value <= block.broadcast && last.value >= block.network
}

export function analyzeOverlaps(snapshot: SnapshotExport) {
  const { addressSpaces = [], prefixes = [], natPolicies = [], natPools = [] } = snapshot.document.spec
  const spaces = new Map(addressSpaces.map(space => [space.logicalKey, space]))
  const pools = new Map(natPools.map(pool => [pool.logicalKey, pool]))
  const rules = natPolicies.flatMap(policy => (policy.rules ?? []).filter(rule =>
    rule.enabled !== false && ['static_prefix', 'twice_nat', 'dynamic_pool', 'masquerade'].includes(rule.mode)
  ).map(rule => ({ name: `${policy.logicalKey} / ${rule.logicalKey}`, rule })))
  const blocks = prefixes.flatMap(prefix => {
    const block = parseCidr(prefix.cidr)
    const space = spaces.get(prefix.addressSpaceRef)
    return block && space ? [{ prefix, block, space }] : []
  })

  return blocks.flatMap(({ prefix: prefixA, block: a, space: spaceA }, index) =>
    blocks.slice(index + 1).flatMap(({ prefix: prefixB, block: b, space: spaceB }) => {
      if (spaceA === spaceB || !overlaps(a, b)) return []
      // 重複区間は、包含されている側の CIDR と一致する。
      const shared = a.prefixLen >= b.prefixLen ? a : b
      const isPairSpace = (space: string) => space === spaceA.logicalKey || space === spaceB.logicalKey
      const matches = (space?: string, cidr?: string) => {
        if (space && !isPairSpace(space)) return false
        if (!cidr) return !!space
        const block = parseCidr(cidr)
        return !!block && overlaps(block, shared)
      }
      const poolMatches = (ref?: string) => {
        const pool = ref ? pools.get(ref) : undefined
        return pool && isPairSpace(pool.addressSpaceRef) && pool.members?.some(member => poolMemberOverlaps(member, shared))
      }
      const natRules = rules.filter(({ rule }) =>
        matches(rule.matchSrcSpaceRef, rule.matchSrcCidr) || matches(rule.matchDstSpaceRef, rule.matchDstCidr) ||
        (rule.translateSrcCidr && matches(rule.translateSrcSpaceRef ?? rule.matchSrcSpaceRef, rule.translateSrcCidr)) ||
        (rule.translateDstCidr && matches(rule.translateDstSpaceRef ?? rule.matchDstSpaceRef, rule.translateDstCidr)) ||
        poolMatches(rule.translateSrcPoolRef) || poolMatches(rule.translateDstPoolRef)
      ).map(({ name }) => name)
      return [{ spaceA, prefixA, spaceB, prefixB, resolved: natRules.length > 0, natRules }]
    })
  )
}
