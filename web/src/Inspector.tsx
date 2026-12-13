import type { Attachment, Hop, LookupResult, NatRule, SnapshotExport, TopologyEdge, TopologyNode, TraceResult } from './contracts'
import { spaceNames, traceRows, verdicts } from './trace'

export function nodeAttachments(snapshot: SnapshotExport, node?: TopologyNode, edge?: TopologyEdge) {
  const spec = snapshot.document.spec
  const connection = spec.connections?.find(item => item.logicalKey === edge?.data.connectionKey)
  const endpoints = [edge?.source, edge?.target]
  const attachmentKey = edge?.id.startsWith('attach:') ? edge.id.slice('attach:'.length) : undefined
  return (spec.attachments ?? []).filter(item =>
    attachmentKey === item.logicalKey || endpoints.includes('att:' + item.logicalKey) ||
    connection?.sourceAttachmentRef === item.logicalKey || connection?.targetAttachmentRef === item.logicalKey ||
    node?.id === 'att:' + item.logicalKey || node?.id === 'net:' + item.networkRef ||
    node?.id === 'fn:' + item.networkFunctionRef)
}

export function LookupDetails({ lookup }: { lookup: LookupResult }) {
  const direction: Record<string, string> = { forward: '順引き', reverse: '逆引き', pool_candidate: 'プール候補' }
  return <section className="inspector-section lookup-results">
    <h3>IP 検索結果 <code>{lookup.queryIp}</code></h3>
    {!lookup.prefixes.length && !lookup.aliases.length && <p>所属プレフィックスと変換候補が見つかりません。</p>}
    {lookup.prefixes.map(match => <p key={match.prefixId}>
      <span className="space-ink" data-space={match.addressSpaceKey}>{match.addressSpaceName || match.addressSpaceKey}</span>
      {' '}<code>{match.cidr}</code>
    </p>)}
    {lookup.aliases.map((alias, index) => <div className="result-row" key={`${alias.natRuleId}:${index}`}>
      <span>{direction[alias.direction]} · {alias.natRuleKey}</span>
      <div><code>{alias.originalSpaceKey} {alias.originalIp}</code>
        {' '}{alias.direction === 'reverse' ? '←' : '↦'}{' '}
        <code>{alias.translatedSpaceKey} {alias.translatedIp || alias.translatedRange}</code></div>
      {alias.advertisedCidr && <small>BGP 広告 <code>{alias.advertisedCidr}</code></small>}
    </div>)}
  </section>
}

function NatMapping({ rule, snapshot, side }: { rule: NatRule; snapshot: SnapshotExport; side: 'Src' | 'Dst' }) {
  const pool = snapshot.document.spec.natPools?.find(item => item.logicalKey === rule[`translate${side}PoolRef`])
  const fromSpace = rule[`match${side}SpaceRef`]
  const toSpace = pool?.addressSpaceRef || rule[`translate${side}SpaceRef`]
  const from = rule[`match${side}Cidr`]
  const to = rule[`translate${side}Cidr`] || pool?.members?.map(member =>
    member.memberCidr || `${member.startIp}〜${member.endIp}`).join('、') || pool?.logicalKey
  const ports = rule[`translate${side}Ports`]
  return <div className="nat-side">
    <strong>{side === 'Src' ? '送信元（SNAT）' : '宛先（DNAT）'}</strong>
    <div className="mapping">
      <div className="space-ink" data-space={fromSpace}><small>{fromSpace || '任意の空間'}</small><code>{from || '任意の IP'}</code></div>
      <span aria-hidden="true">↦</span>
      <div className="space-ink" data-space={toSpace}><small>{toSpace || '同じ空間'}</small><code>{to || '維持'}</code>
        {ports && <small>ポート <code>{ports.from}〜{ports.to}</code></small>}</div>
    </div>
  </div>
}

function Boundary({ attachment, snapshot }: { attachment: Attachment; snapshot: SnapshotExport }) {
  const policy = snapshot.document.spec.securityPolicies?.find(item => item.logicalKey === attachment.securityPolicyRef)
  return <div className="result-row">
    <strong>{attachment.name || attachment.logicalKey}</strong>
    {attachment.associatedRouteTableRef && <p>関連付け <code>{attachment.associatedRouteTableRef}</code></p>}
    {!!attachment.propagateTo?.length && <p>経路伝播 <code>{attachment.propagateTo.join('、')}</code></p>}
    {policy && <p>セキュリティポリシー <code>{policy.logicalKey}</code>{policy.completeness === 'incomplete'
      ? <span className="warning"> · ルール未収集。経路判定が判定不能になる場合があります。</span>
      : <> · {policy.completeness === 'complete' ? '収集済み' : policy.completeness}</>}</p>}
  </div>
}

export function NodeDetails({ snapshot, node, edge, selectAttachment, edit, attachmentKey }: {
  snapshot: SnapshotExport; node?: TopologyNode; edge?: TopologyEdge; attachmentKey: string
  selectAttachment: (key: string) => void; edit?: () => void
}) {
  const spec = snapshot.document.spec
  const related = nodeAttachments(snapshot, node, edge)
  const picked = spec.attachments?.find(item => item.logicalKey === attachmentKey)
  const boundaries = picked ? [picked] : related
  const natKeys = new Set(boundaries.flatMap(item => [item.inboundNatPolicyRef, item.outboundNatPolicyRef]))
  natKeys.add(edge?.data.natSummary)
  natKeys.add(node?.data.natPolicyKey)
  const policies = (spec.natPolicies ?? []).filter(item => natKeys.has(item.logicalKey))
  const ads = (spec.routeAdvertisements ?? []).filter(adv => boundaries.some(item => item.logicalKey === adv.viaAttachmentRef) ||
    !!edge?.data.connectionKey && edge.data.connectionKey === adv.viaConnectionRef)
  return <>
    <section className="inspector-section">
      <div className="detail-title">
        <div><h3>{node?.data.label || edge?.label || edge?.data.connectionKey || (edge ? '接続' : 'NAT 境界')}</h3>
          {node && <code>{node.data.logicalKey}</code>}</div>
        {edit && <button type="button" onClick={edit}>編集・削除</button>}
      </div>
      {node?.data.cidrs.map(cidr => <p key={cidr}><code>{cidr}</code></p>)}
      {node?.data.hasOverlap && <p className="warning">重複 CIDR · {node.data.overlapSpaces.join('、')}</p>}
      <label>NAT 境界を選択<select value={attachmentKey} onChange={event => selectAttachment(event.target.value)}>
        <option value="">{node || edge ? '選択対象に関連する境界' : '境界を選択'}</option>
        {(spec.attachments ?? []).filter(item => item.inboundNatPolicyRef || item.outboundNatPolicyRef).map(item =>
          <option key={item.logicalKey} value={item.logicalKey}>{item.name}</option>)}
      </select></label>
    </section>
    {policies.map(policy => <section className="inspector-section" key={policy.logicalKey}>
      <h3>NAT 変換 · {policy.name}</h3>
      {[...(policy.rules ?? [])].sort((left, right) => left.priority - right.priority).map(rule =>
        <div className="rule" key={rule.logicalKey}>
          <div className="rule-heading">
            <strong>{rule.logicalKey}</strong><code>{rule.mode}</code>
          </div>
          <small>優先度 {rule.priority}{rule.preserveHostBits ? ' · ホスト部維持' : ''}{rule.enabled === false ? ' · 無効' : ''}</small>
          <div className="nat-columns"><NatMapping rule={rule} snapshot={snapshot} side="Src" />
            <NatMapping rule={rule} snapshot={snapshot} side="Dst" /></div>
        </div>)}
    </section>)}
    {!!ads.length && <section className="inspector-section"><h3>BGP 経路広告</h3>{ads.map(adv =>
      <div className="result-row mono" key={adv.logicalKey}>
        <span className="space-ink" data-space={adv.originSpaceRef}>{adv.originSpaceRef} {adv.originPrefix}</span>
        {' ↦ '}<span className="space-ink" data-space={adv.advertisedSpaceRef}>{adv.advertisedSpaceRef} {adv.advertisedPrefix}</span>
      </div>)}</section>}
    {!!boundaries.length && <section className="inspector-section"><h3>ルーティングとセキュリティ</h3>
      {boundaries.map(item => <Boundary key={item.logicalKey} attachment={item} snapshot={snapshot} />)}</section>}
    {node?.type === 'routeTableNode' && <section className="inspector-section">
      <h3>経路エントリ</h3>
      {spec.routeTables?.find(table => table.logicalKey === node.data.logicalKey)?.entries?.map(item =>
        <p key={item.logicalKey}><code>{item.destination}</code> → <code>{item.nextHopAttachmentRef || item.nextHopFunctionRef ||
          item.nextHopConnectionRef || item.nextHopKind}</code>{item.active === false && ' · 無効'}</p>)}
    </section>}
  </>
}

function PacketChanges({ hop, names }: { hop: Hop; names: Record<string, string> }) {
  const { inputState: before, state: after } = hop
  const value = (next: string, previous: string) => next === previous ? <code>{next}</code>
    : <><code>{previous}</code><span aria-hidden="true"> → </span><mark><code>{next}</code></mark></>
  return <dl className="packet">
    <dt>送信元空間</dt><dd>{value(names[after.srcSpaceId] ?? after.srcSpaceId, names[before.srcSpaceId] ?? before.srcSpaceId)}</dd>
    <dt>送信元 IP</dt><dd>{value(after.srcPrefix, before.srcPrefix)}</dd>
    <dt>宛先空間</dt><dd>{value(names[after.dstSpaceId] ?? after.dstSpaceId, names[before.dstSpaceId] ?? before.dstSpaceId)}</dd>
    <dt>宛先 IP</dt><dd>{value(after.dstIp, before.dstIp)}</dd>
    {(before.srcPort || after.srcPort || before.dstPort || after.dstPort)
      ? <><dt>ポート（送信元 → 宛先）</dt>
        <dd>{value(String(after.srcPort ?? '未指定'), String(before.srcPort ?? '未指定'))}{' → '}
          {value(String(after.dstPort ?? '未指定'), String(before.dstPort ?? '未指定'))}</dd></>
      : null}
  </dl>
}

export function TraceDetails({ result, snapshot, focus }: {
  result: TraceResult; snapshot: SnapshotExport; focus: (rowId: string, nodeId: string) => void
}) {
  const names = spaceNames(snapshot)
  const resolved = result.resolvedInitialDst
  const { spec } = snapshot.document
  const rows = traceRows(result.forwardHops.root)
  const failure = (result.returnPath.status === result.status
    ? traceRows(result.returnPath.root ?? null).find(({ hop }) => hop.status === result.status)
    : undefined) ?? rows.find(({ hop }) => hop.status === result.status)
  const hop = failure?.hop
  const attachment = spec.attachments?.find(item => 'att:' + item.logicalKey === hop?.nodeId)
  const networkFunction = spec.networkFunctions?.find(item => item.logicalKey === attachment?.networkFunctionRef)
  const routeTable = spec.routeTables?.find(item => item.logicalKey === hop?.appliedRouteTableKey)
  const policy = spec.securityPolicies?.find(item => item.logicalKey === hop?.appliedSecPolicyKey)
  return <>
    <section className="inspector-section">
      <h3 className={`verdict ${result.status}`}>{verdicts[result.status]}</h3>
      <p>{result.summary}</p>
      {result.status !== 'reachable' && hop && <div className={`verdict-callout ${result.status}`}>
        <h4>{result.status === 'unreachable' ? '遮断地点' : '判定不能地点'} · {networkFunction?.name || hop.nodeLabel || hop.nodeId || '送信元'}</h4>
        <p>{hop.reason}</p>
        <dl className="packet">
          <dt>宛先</dt><dd>{names[hop.state.dstSpaceId] ?? hop.state.dstSpaceId} <code>{hop.state.dstIp}</code></dd>
          {hop.appliedRouteTableKey && <><dt>経路表</dt><dd>{routeTable?.name || hop.appliedRouteTableKey} <code>{hop.appliedRouteDestination}</code></dd></>}
          {hop.appliedSecPolicyKey && <><dt>セキュリティポリシー</dt><dd>{policy?.name || hop.appliedSecPolicyKey}</dd></>}
          {hop.appliedNatRuleKey && <><dt>NAT ルール</dt><dd><code>{hop.appliedNatRuleKey}</code></dd></>}
        </dl>
      </div>}
      {resolved && <p>送信元視点の宛先エイリアス <code>{names[resolved.translatedSpaceId] ?? resolved.translatedSpaceId}: {resolved.translatedIp}</code> へ自動解決して解析しました。</p>}
      <h4>復路の対称性</h4>
      <p>{result.returnPath.root ? (result.returnPath.symmetric ? '対称' : '非対称') : '評価なし'} · {result.returnPath.summary}</p>
    </section>
    <section className="inspector-section">
      <h3>ホップ別アドレス変遷</h3>
      <ol className="timeline">
        {rows.map(({ id, hop }) => <li key={id}>
          <button type="button" className="hop-button" onClick={() => focus(id, hop.nodeId)}>
            <span className="hop-index">{hop.hopIndex + 1}</span><strong>{hop.nodeLabel || hop.nodeId || '送信元'}</strong>
            <small>{verdicts[hop.status]}</small>
          </button>
          <p>{hop.reason}</p>
          <PacketChanges hop={hop} names={names} />
          {hop.appliedRouteTableKey && <p>経路 <code>{hop.appliedRouteTableKey} {hop.appliedRouteDestination}</code></p>}
          {hop.appliedNatRuleKey && <p>NAT <code>{hop.appliedNatRuleKey}</code> {hop.translationSummary}</p>}
          {hop.appliedSecPolicyKey && <p>セキュリティ <code>{hop.appliedSecPolicyKey} {hop.appliedSecRuleId}</code></p>}
        </li>)}
      </ol>
    </section>
  </>
}
