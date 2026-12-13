// Go の JSON タグに合わせた API の型。

export const views = {
  logical: '論理構成',
  overview: '全体回線',
  ipam: 'アドレス管理',
  routing: 'ルーティング',
  trace: '経路トレース',
} as const

export type ViewKind = keyof typeof views
export type NodeKind = 'cloudAccount' | 'networkGroup' | 'networkFunction' | 'attachment' | 'prefixBlock' | 'routeTableNode' | 'traceHop'
export type Protocol = 'tcp' | 'udp' | 'icmp'
export type TraceStatus = 'reachable' | 'unreachable' | 'indeterminate'

export interface SnapshotDocument {
  apiVersion: string
  kind: string
  metadata: Metadata
  spec: Spec
}

export interface Metadata {
  name: string
  description?: string
}

export interface Spec {
  addressSpaces?: AddressSpace[]
  cloudAccounts?: CloudAccount[]
  routingDomains?: RoutingDomain[]
  prefixes?: PrefixSpec[]
  ipAddresses?: IPAddress[]
  networks?: Network[]
  networkFunctions?: NetworkFunction[]
  routeTables?: RouteTable[]
  natPools?: NatPool[]
  natPolicies?: NatPolicy[]
  securityPolicies?: SecurityPolicy[]
  attachments?: Attachment[]
  connections?: Connection[]
  routeAdvertisements?: RouteAdvertisement[]
}

export interface PortRange {
  from: number
  to: number
}

export interface AddressSpace {
  logicalKey: string
  name: string
  description?: string
  properties?: Record<string, unknown>
}

export interface CloudAccount {
  logicalKey: string
  provider: 'aws' | 'azure' | 'gcp' | 'onprem' | 'other'
  externalAccountId?: string
  name: string
  regionDefault?: string
  description?: string
  properties?: Record<string, unknown>
}

export interface RoutingDomain {
  logicalKey: string
  cloudAccountRef?: string
  name: string
  kind: 'vpc' | 'vrf' | 'transit_hub' | 'virtual_wan' | 'ncc_hub' | 'global' | 'other'
  description?: string
  properties?: Record<string, unknown>
}

export interface PrefixSpec {
  logicalKey: string
  addressSpaceRef: string
  parentRef?: string
  cidr: string
  role: 'container' | 'vpc_block' | 'subnet' | 'nat_pool' | 'loopback' | 'point_to_point' | 'other'
  status: 'active' | 'reserved' | 'planned' | 'deprecated'
  description?: string
  properties?: Record<string, unknown>
}

export interface IPAddress {
  logicalKey: string
  addressSpaceRef: string
  prefixRef?: string
  address: string
  role?: string
  status: 'active' | 'reserved' | 'dhcp' | 'deprecated'
  dnsName?: string
  description?: string
  properties?: Record<string, unknown>
}

export interface Network {
  logicalKey: string
  addressSpaceRef: string
  cloudAccountRef?: string
  parentNetworkRef?: string
  defaultRoutingDomainRef?: string
  name: string
  kind: 'vpc' | 'vnet' | 'subnet' | 'vlan' | 'lan_segment' | 'other'
  region?: string
  availabilityZone?: string
  externalId?: string
  description?: string
  properties?: Record<string, unknown>
  prefixRefs?: string[]
}

export interface NetworkFunction {
  logicalKey: string
  cloudAccountRef?: string
  routingDomainRef?: string
  name: string
  kind: 'transit_hub' | 'nat_gateway' | 'vpn_gateway' | 'firewall' | 'router' | 'load_balancer' | 'service_endpoint' | 'other'
  provider: 'aws' | 'azure' | 'gcp' | 'onprem' | 'other'
  region?: string
  externalId?: string
  description?: string
  properties?: Record<string, unknown>
}

export interface RouteTable {
  logicalKey: string
  routingDomainRef: string
  name: string
  kind: 'subnet' | 'main' | 'transit_gateway' | 'vrf' | 'effective' | 'system' | 'other'
  externalId?: string
  description?: string
  properties?: Record<string, unknown>
  entries?: RouteEntry[]
}

export interface NatPool {
  logicalKey: string
  addressSpaceRef: string
  name: string
  description?: string
  properties?: Record<string, unknown>
  members?: NatPoolMember[]
}

export interface NatPolicy {
  logicalKey: string
  name: string
  description?: string
  properties?: Record<string, unknown>
  rules?: NatRule[]
}

export interface SecurityPolicy {
  logicalKey: string
  cloudAccountRef?: string
  name: string
  kind: string
  completeness: string
  defaultInboundAction: string
  defaultOutboundAction: string
  externalId?: string
  description?: string
  properties?: Record<string, unknown>
  rules?: SecurityRule[]
}

export interface Attachment {
  logicalKey: string
  name: string
  kind: 'tgw_vpc' | 'tgw_vpn' | 'tgw_dx' | 'tgw_peering' | 'vwan_connection' | 'ncc_spoke' | 'router_interface' | 'nat_attachment' | 'endpoint_interface' | 'other'
  networkRef?: string
  networkFunctionRef?: string
  routingDomainRef?: string
  associatedRouteTableRef?: string
  importPolicy?: Record<string, unknown>
  exportPolicy?: Record<string, unknown>
  inboundNatPolicyRef?: string
  outboundNatPolicyRef?: string
  securityPolicyRef?: string
  status: 'active' | 'pending' | 'down' | 'detached'
  externalId?: string
  description?: string
  properties?: Record<string, unknown>
  propagateTo?: string[]
}

export interface Connection {
  logicalKey: string
  name: string
  kind: 'vpn' | 'direct_connect' | 'express_route' | 'cloud_interconnect' | 'vpc_peering' | 'vnet_peering' | 'transit_peering' | 'physical_link' | 'other'
  sourceAttachmentRef: string
  targetAttachmentRef: string
  bgpEnabled?: boolean
  bandwidthMbps?: number
  status: 'active' | 'degraded' | 'down' | 'planned'
  externalId?: string
  description?: string
  properties?: Record<string, unknown>
}

export interface RouteAdvertisement {
  logicalKey: string
  originSpaceRef: string
  originPrefix: string
  advertisedSpaceRef: string
  advertisedPrefix: string
  viaAttachmentRef?: string
  viaConnectionRef?: string
  protocol: 'bgp' | 'static_sync' | 'system'
  natRuleRef?: string
  status: 'active' | 'filtered' | 'withdrawn'
  properties?: Record<string, unknown>
}

export interface RouteEntry {
  logicalKey: string
  destination: string
  nextHopKind: string
  nextHopAttachmentRef?: string
  nextHopFunctionRef?: string
  nextHopConnectionRef?: string
  nextHopSpaceRef?: string
  nextHopIp?: string
  matchCondition?: Record<string, unknown>
  origin: string
  priority?: number
  adminDistance?: number
  metric?: number
  active?: boolean
  description?: string
}

export interface NatPoolMember {
  logicalKey: string
  memberCidr?: string
  startIp?: string
  endIp?: string
}

export interface NatRule {
  logicalKey: string
  priority: number
  mode: 'static_host' | 'static_prefix' | 'dynamic_pool' | 'masquerade' | 'port_translation' | 'twice_nat' | 'identity'
  description?: string
  matchSrcSpaceRef?: string
  matchSrcCidr?: string
  matchDstSpaceRef?: string
  matchDstCidr?: string
  matchProtocol?: 'any' | 'tcp' | 'udp' | 'icmp'
  matchSrcPorts?: PortRange
  matchDstPorts?: PortRange
  matchNextHop?: Record<string, unknown>
  translateSrcSpaceRef?: string
  translateSrcCidr?: string
  translateSrcPoolRef?: string
  translateSrcPorts?: PortRange
  translateDstSpaceRef?: string
  translateDstCidr?: string
  translateDstPoolRef?: string
  translateDstPorts?: PortRange
  preserveHostBits?: boolean
  stateful?: boolean
  reversible?: boolean
  enabled?: boolean
  properties?: Record<string, unknown>
}

export interface SecurityRule {
  logicalKey: string
  direction: 'inbound' | 'outbound'
  priority: number
  action: 'allow' | 'deny'
  protocol: 'any' | 'tcp' | 'udp' | 'icmp'
  srcSpaceRef?: string
  srcCidr?: string
  srcPorts?: PortRange
  dstSpaceRef?: string
  dstCidr?: string
  dstPorts?: PortRange
  stateful?: boolean
  description?: string
}

export interface Position {
  x: number
  y: number
}

export interface Viewport extends Position {
  zoom: number
}

export interface Layout {
  nodePositions: Record<string, Position>
  collapsedNodes: string[]
  viewport: Viewport
}

export interface TopologyNode {
  id: string
  type: NodeKind
  parentId?: string
  position: Position
  pinned: boolean
  collapsed: boolean
  data: NodeData
}

export interface NodeData extends Space {
  label: string
  logicalKey: string
  resourceId: string
  resourceKind: string
  provider?: string
  cidrs: string[]
  hasOverlap: boolean
  overlapSpaces: string[]
  routingDomainKey?: string
  associatedRouteTableKey?: string
  propagatedRouteTableKeys: string[]
  natPolicyKey?: string
  natModes: NatRule['mode'][]
  natRuleSummaries: NatRule[]
  routeAdvertisements: RouteAdvertisement[]
  securityPolicyKey?: string
  securityCompleteness?: SecurityPolicy['completeness']
  isolated: boolean
  sampleIp?: string
}

export interface TopologyEdge {
  id: string
  source: string
  target: string
  label: string
  data: EdgeData
}

export interface EdgeData {
  edgeKind: string
  connectionKey?: string
  natSummary?: string
  bgpAdvertisement?: string
  status?: string
}

export interface Summary {
  addressSpaceCount: number
  overlapPairCount: number
  natRuleCount: number
  isolatedAttachmentCount: number
}

export interface TopologyView {
  viewKind: ViewKind
  nodes: TopologyNode[]
  edges: TopologyEdge[]
  collapsedNodes: string[]
  summary: Summary
}

export interface Space {
  addressSpaceId: string
  addressSpaceKey: string
  addressSpaceName: string
}

export interface Prefix extends Space {
  prefixId: string
  prefixKey: string
  cidr: string
}

export interface Overlap {
  left: Prefix
  right: Prefix
}

export interface PrefixMatch extends Prefix {
  role: string
  matchedNodeIds: string[]
}

export interface Alias {
  direction: 'forward' | 'reverse' | 'pool_candidate'
  originalSpaceId?: string
  originalSpaceKey?: string
  originalIp?: string
  translatedSpaceId?: string
  translatedSpaceKey?: string
  translatedIp?: string
  translatedRange?: string
  natPolicyKey: string
  natRuleId: string
  natRuleKey: string
  natMode: NatRule['mode']
  preserveHostBits: boolean
  attachmentKey?: string
  advertisedCidr?: string
  highlightNodeIds: string[]
}

export interface LookupResult {
  queryIp: string
  prefixes: PrefixMatch[]
  aliases: Alias[]
}

export interface TraceRequest {
  srcSpaceId: string
  srcIp: string
  srcPort?: number
  dstSpaceId: string
  dstIp: string
  dstPort?: number
  protocol: Protocol
  autoResolveAlias?: boolean
}

export interface PacketState {
  srcSpaceId: string
  srcPrefix: string
  srcPort?: number
  dstSpaceId: string
  dstIp: string
  dstPort?: number
  protocol: Protocol
  routingDomainId?: string
  attachmentId?: string
  networkId?: string
}

export interface Hop {
  hopIndex: number
  nodeId: string
  nodeLabel: string
  nodeKind: string
  inputState: PacketState
  state: PacketState
  natTranslated: boolean
  translationSummary?: string
  appliedRouteTableKey?: string
  appliedRouteDestination?: string
  appliedRouteId?: string
  appliedNatRuleKey?: string
  appliedNatRuleId?: string
  appliedSecPolicyKey?: string
  appliedSecRuleId?: string
  securityCompleteness?: SecurityPolicy['completeness']
  status: TraceStatus
  reason: string
  children: Hop[]
}

export interface InitialDestination {
  originalSpaceId: string
  originalIp: string
  translatedSpaceId: string
  translatedIp: string
  natRuleKey: string
  summary: string
}

export interface Hops {
  root: Hop | null
}

export interface ReturnPath {
  status: TraceStatus
  symmetric: boolean
  summary: string
  root?: Hop
}

export interface TraceResult {
  status: TraceStatus
  summary: string
  resolvedInitialDst?: InitialDestination
  forwardHops: Hops
  returnPath: ReturnPath
  highlightNodeIds: string[]
  highlightEdgeIds: string[]
  blockedAtNodeId?: string
  indeterminateAtNodeIds: string[]
}

export interface Workspace {
  id: string
  slug: string
  name: string
}

export interface Snapshot {
  id: string
  workspaceId: string
  name: string
  kind: 'working' | 'design' | 'discovered' | 'plan'
  isImmutable: boolean
}

export interface Identity {
  id: string
  displayName: string
  csrfToken: string
  authMode: 'none' | 'cookie' | 'iap' | 'oidc' | 'api_token'
}

export interface Problem {
  type: string
  title: string
  status: number
  detail: string
}

export interface SnapshotExport {
  document: SnapshotDocument
  resourceIds: Record<string, Record<string, string>>
}

export const resourceGroups = {
  addressSpaces: { path: 'address-spaces', label: 'アドレス空間' },
  prefixes: { path: 'prefixes', label: 'プレフィックス' },
  ipAddresses: { path: 'ip-addresses', label: 'IP アドレス' },
  networks: { path: 'networks', label: 'ネットワーク' },
  networkFunctions: { path: 'network-functions', label: 'ネットワーク機能' },
  attachments: { path: 'attachments', label: 'アタッチメント' },
  connections: { path: 'connections', label: '接続' },
  routeTables: { path: 'route-tables', label: 'ルートテーブル' },
  natPolicies: { path: 'nat-policies', label: 'NAT ポリシー' },
} as const

export type ResourceGroup = keyof typeof resourceGroups
export type ResourceSpec<G extends ResourceGroup> = NonNullable<Spec[G]>[number]
export interface Resource<G extends ResourceGroup> {
  id: string
  spec: ResourceSpec<G>
}
