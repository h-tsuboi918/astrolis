import { expect, it } from 'vitest'
import type { IPAddress, PrefixSpec, SnapshotExport } from './contracts'
import { analyzeOverlaps, calculatePrefixUtilization, cidrContains, cidrOverlaps, findAvailableSubnets,
  ipInCidr, parseCidr, suggestNextAvailableIp } from './ipam'

const prefix = (logicalKey: string, cidr: string, addressSpaceRef = 'a', parentRef?: string): PrefixSpec =>
  ({ logicalKey, cidr, addressSpaceRef, parentRef, role: 'subnet', status: 'active' })
const ip = (address: string, addressSpaceRef = 'a', prefixRef?: string): IPAddress =>
  ({ logicalKey: address, address, addressSpaceRef, prefixRef, status: 'active' })

it('IPv4 のホスト部を丸め、IPv6 の全空間を正確に計算する', () => {
  expect(parseCidr('192.0.2.78/26')).toEqual({
    family: 4, network: 0xc0000240n, broadcast: 0xc000027fn, prefixLen: 26, total: 64n,
  })
  expect(parseCidr('::/0')).toEqual({ family: 6, network: 0n, broadcast: (1n << 128n) - 1n, prefixLen: 0, total: 1n << 128n })
  expect(parseCidr('::ffff:192.0.2.1/128')?.network).toBe(0xffffc0000201n)
})

it.each(['2001:::1/64', '1::2::3/64', '1:2:3:4:5:6:7::8/64', '1:2:3/64', '::%eth0/64',
  '300.0.0.1/24', '010.0.0.1/24', '10.0.0.1/33', '::/129', '::/01', '::/-1', '::/64/1', '::', '::/64\n']
)('不正な CIDR %j を拒否する', input => expect(parseCidr(input)).toBeNull())

it('包含・重複・IP 所属をファミリーと境界で判定する', () => {
  expect(cidrContains('2001:db8::/32', '2001:db8:1::/48')).toBe(true)
  expect(cidrContains('2001:db8:1::/48', '2001:db8::/32')).toBe(false)
  expect(cidrContains('10.0.0.0/8', '10.0.0.0/8')).toBe(true)
  expect(cidrOverlaps('10.0.0.0/24', '10.0.0.128/25')).toBe(true)
  expect(cidrOverlaps('10.0.0.0/24', '10.0.1.0/24')).toBe(false)
  expect(cidrOverlaps('0.0.0.0/0', '::/0')).toBe(false)
  expect(ipInCidr('2001:0DB8:0000:0::1', '2001:db8::/127')).toBe(true)
  expect(ipInCidr('2001:db8::2', '2001:db8::/127')).toBe(false)
  expect(ipInCidr('192.0.2.1', '::ffff:192.0.2.1/128')).toBe(false)
})

it('同じ空間にある子と孫の区間を和集合で集計する', () => {
  const root = prefix('root', '10.0.0.0/24')
  const children = [prefix('grandchild', '10.0.0.0/26', 'a', 'child'),
    prefix('child', '10.0.0.0/25', 'a', 'root'), prefix('implicit', '10.0.0.128/26'),
    prefix('other', '10.0.0.192/26', 'b', 'root')]
  expect(calculatePrefixUtilization(root, [root, ...children], [ip('10.0.0.1', 'a', 'grandchild')])).toEqual({
    percent: 75, usedLabel: '192 / 256 アドレス', kind: 'children', childCount: 3, ipCount: 1,
  })
})

it.each([['10.0.0.0/30', '10.0.0.1', 50], ['10.0.0.0/31', '10.0.0.0', 50],
  ['10.0.0.0/32', '10.0.0.0', 100], ['2001:db8::/126', '2001:db8::', 25]]
)('リーフ %s の利用率を利用可能ホスト数で計算する', (cidr, address, percent) => {
  const leaf = prefix('leaf', cidr)
  expect(calculatePrefixUtilization(leaf, [leaf], [ip(address), ip(address, 'b')]))
    .toMatchObject({ percent, kind: 'ips', ipCount: 1, childCount: 0 })
})

it('占有ブロックを飛ばして空きサブネットを昇順で返す', () => {
  expect(findAvailableSubnets('10.0.0.0/16', ['10.0.0.0/17', '10.0.128.64/26'], 24, 2))
    .toEqual(['10.0.129.0/24', '10.0.130.0/24'])
  expect(findAvailableSubnets('::/0', ['::/1'], 128, 2)).toEqual(['8000::/128', '8000::1/128'])
  expect(findAvailableSubnets('10.0.0.0/24', ['10.0.0.0/23'], 28)).toEqual([])
  expect(findAvailableSubnets('::/64', [], 63)).toEqual([])
})

it('最小の空き IP を提案し、ホストの特殊境界と枯渇を扱う', () => {
  expect(suggestNextAvailableIp('10.0.0.0/29', ['10.0.0.1', '10.0.0.3', '10.0.0.7'])).toBe('10.0.0.2')
  expect(suggestNextAvailableIp('10.0.0.0/30', ['10.0.0.1', '10.0.0.2'])).toBeNull()
  expect(suggestNextAvailableIp('10.0.0.0/31', [])).toBe('10.0.0.0')
  expect(suggestNextAvailableIp('10.0.0.1/32', [])).toBe('10.0.0.1')
  expect(suggestNextAvailableIp('2001:db8::/64', ['2001:0DB8:0:0:0:0:0:0'])).toBe('2001:db8::1')
  expect(suggestNextAvailableIp('不正', [])).toBeNull()
})

it('別空間の重複に関連する有効な NAT ルールを抽出する', () => {
  const snapshot: SnapshotExport = {
    document: { apiVersion: 'astrolis.io/v1alpha1', kind: 'NetworkSnapshot', metadata: { name: '構成' }, spec: {
      addressSpaces: [{ logicalKey: 'a', name: '本番' }, { logicalKey: 'b', name: '開発' }],
      prefixes: [prefix('a', '10.0.0.0/24'), prefix('b', '10.0.0.0/25', 'b'),
        prefix('a6', '2001:db8::/64'), prefix('b6', '2001:db8::/64', 'b')],
      natPools: [{ logicalKey: 'pool', name: 'プール', addressSpaceRef: 'a',
        members: [{ logicalKey: 'range', startIp: '10.0.0.4', endIp: '10.0.0.8' }] }],
      natPolicies: [{ logicalKey: 'nat', name: '変換', rules: [
        { logicalKey: 'static', mode: 'static_prefix', priority: 1, matchSrcSpaceRef: 'a', matchSrcCidr: '10.0.0.0/24' },
        { logicalKey: 'twice', mode: 'twice_nat', priority: 2, translateDstSpaceRef: 'b', translateDstCidr: '10.0.0.0/25' },
        { logicalKey: 'pool', mode: 'dynamic_pool', priority: 3, translateDstPoolRef: 'pool' },
        { logicalKey: 'masq', mode: 'masquerade', priority: 4, matchSrcSpaceRef: 'a', matchSrcCidr: '10.0.0.0/24' },
        { logicalKey: 'disabled', mode: 'twice_nat', priority: 5, matchSrcSpaceRef: 'b', enabled: false },
        { logicalKey: 'identity', mode: 'identity', priority: 6, matchSrcSpaceRef: 'a' },
        { logicalKey: 'outside', mode: 'static_prefix', priority: 7, matchSrcSpaceRef: 'a', matchSrcCidr: '10.0.0.128/25' },
      ] }],
    } }, resourceIds: {},
  }
  const rows = analyzeOverlaps(snapshot)
  expect(rows).toHaveLength(2)
  expect(rows[0]).toMatchObject({ spaceA: { logicalKey: 'a' }, prefixA: { logicalKey: 'a' }, spaceB: { logicalKey: 'b' },
    prefixB: { logicalKey: 'b' }, resolved: true })
  expect(rows[0].natRules).toEqual(expect.arrayContaining(['nat / static', 'nat / twice', 'nat / pool', 'nat / masq']))
  expect(rows[0].natRules).toHaveLength(4)
  expect(rows[1]).toMatchObject({ resolved: false, natRules: [] })
})
