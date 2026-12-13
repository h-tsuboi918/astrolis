import { useId, useState } from 'react'
import type { SnapshotExport, TraceRequest } from './contracts'
import { ipInCidr, suggestNextAvailableIp } from './ipam'

export type Endpoint = { spaceId: string; address: string }
export const emptyEndpoint: Endpoint = { spaceId: '', address: '' }

const presets = [
  { label: '東京 DC → AWS 本番', from: 'onprem-prod', src: '10.0.1.25', to: 'aws-prod', dst: '10.0.10.10' },
  { label: 'AWS 本番 → Azure 共有', from: 'aws-prod', src: '10.0.10.10', to: 'azure-hub', dst: '10.50.1.10' },
  { label: 'AWS 本番 → AWS 開発', from: 'aws-prod', src: '10.0.10.10', to: 'aws-dev', dst: '10.0.0.50' },
]

export function parseEndpoint(value: string): { ip: string; port?: number } {
  const v = value.trim()
  const parts = /^(?:\[([^\]]+)\]|([^:]+)):(\d+)$/.exec(v)
  if (!parts) return { ip: v }
  const port = Number(parts[3])
  if (port > 65535) throw new Error('ポートは 0 から 65535 の範囲で指定してください。')
  return { ip: parts[1] ?? parts[2], port }
}

function EndpointField({ label, value, change, snapshot }: {
  label: string; value: Endpoint; change: (value: Endpoint) => void; snapshot: SnapshotExport
}) {
  const id = useId()
  const ids = snapshot.resourceIds.addressSpaces ?? {}
  const addresses = (snapshot.document.spec.ipAddresses ?? []).filter(ip => ids[ip.addressSpaceRef] === value.spaceId)
  const prefixes = (snapshot.document.spec.prefixes ?? []).filter(prefix => ids[prefix.addressSpaceRef] === value.spaceId)
  const belongs = (ip: typeof addresses[number], prefix: typeof prefixes[number]) =>
    ip.prefixRef === prefix.logicalKey || ipInCidr(ip.address, prefix.cidr)
  const subnets = prefixes.filter(prefix => prefix.role === 'subnet' && !addresses.some(ip => belongs(ip, prefix)))
  return <fieldset className="endpoint">
    <legend>{label}</legend>
    <select required aria-label={label + ' のアドレス空間'} value={value.spaceId}
      onChange={event => change({ ...value, spaceId: event.target.value })}>
      <option value="">空間を選択</option>
      {(snapshot.document.spec.addressSpaces ?? []).map(space =>
        <option key={space.logicalKey} value={ids[space.logicalKey]}>{space.name}</option>)}
    </select>
    <input required className="mono" aria-label={label + ' の IP アドレス'} placeholder="IP または IP:ポート"
      value={value.address} list={id} onChange={event => change({ ...value, address: event.target.value })} />
    <datalist id={id}>
      {addresses.map(ip => {
        const prefix = prefixes.find(item => item.logicalKey === ip.prefixRef) ?? prefixes.find(item => item.role === 'subnet' && belongs(ip, item))
        return <option key={ip.logicalKey} value={ip.address}>{ip.dnsName || ip.logicalKey}{prefix ? ` (${prefix.cidr})` : ''}</option>
      })}
      {subnets.map(prefix => {
        const address = suggestNextAvailableIp(prefix.cidr, [])
        return address && <option key={prefix.logicalKey} value={address}>{prefix.logicalKey} ({prefix.cidr})</option>
      })}
    </datalist>
  </fieldset>
}

export const defaultTraceSettings = { protocol: 'tcp', port: '443' } satisfies TraceSettings
export type TraceSettings = { protocol: TraceRequest['protocol']; port: string }

export function buildTraceQuery(from: Endpoint, to: Endpoint, { protocol, port }: TraceSettings): TraceRequest {
  const src = parseEndpoint(from.address)
  const dst = parseEndpoint(to.address)
  const dstPort = dst.port ?? (protocol === 'icmp' || !port ? undefined : Number(port))
  if (dstPort !== undefined && (!Number.isInteger(dstPort) || dstPort < 0 || dstPort > 65535)) {
    throw new Error('ポートは 0 から 65535 の範囲で指定してください。')
  }
  return { srcSpaceId: from.spaceId, srcIp: src.ip, srcPort: src.port, dstSpaceId: to.spaceId,
    dstIp: dst.ip, dstPort, protocol, autoResolveAlias: true }
}

export function PathQueryBar({ snapshot, from, to, setFrom, setTo, settings, setSettings, submit, clear, busy }: {
  snapshot: SnapshotExport; from: Endpoint; to: Endpoint
  setFrom: (value: Endpoint) => void; setTo: (value: Endpoint) => void
  settings: TraceSettings; setSettings: (value: TraceSettings) => void
  submit: (from: Endpoint, to: Endpoint, settings: TraceSettings) => void; clear: () => void; busy: boolean
}) {
  const [preset, setPreset] = useState('')
  const ids = snapshot.resourceIds.addressSpaces ?? {}
  const { protocol, port } = settings

  return <form className="path-bar" aria-label="通信経路の解析" onSubmit={event => { event.preventDefault(); submit(from, to, settings) }}>
    <EndpointField label="From" value={from} snapshot={snapshot} change={setFrom} />
    <span className="path-arrow" aria-hidden="true">→</span>
    <EndpointField label="To" value={to} snapshot={snapshot} change={setTo} />
    <label>プロトコル<select value={protocol} onChange={event => setSettings({ ...settings, protocol: event.target.value as TraceRequest['protocol'] })}>
      <option value="tcp">TCP</option><option value="udp">UDP</option><option value="icmp">ICMP</option>
    </select></label>
    <label>宛先ポート<input className="port mono" type="number" min={0} max={65535} value={port}
      disabled={protocol === 'icmp'} onChange={event => setSettings({ ...settings, port: event.target.value })} /></label>
    <label>代表経路<select value={preset} onChange={event => {
      const value = event.target.value
      setPreset(value)
      if (!value) return
      const example = presets[Number(value)]
      const source = { spaceId: ids[example.from], address: example.src }
      const target = { spaceId: ids[example.to], address: example.dst }
      setFrom(source)
      setTo(target)
      setSettings(defaultTraceSettings)
      submit(source, target, defaultTraceSettings)
    }}>
      <option value="">経路を選択</option>
      {presets.map((example, index) => <option key={example.label} value={index}
        disabled={!ids[example.from] || !ids[example.to]}>{example.label}</option>)}
    </select></label>
    <div className="path-actions">
      <button className="primary" disabled={busy}>{busy ? '解析中…' : '経路を解析'}</button>
      <button type="button" onClick={() => {
        setFrom(emptyEndpoint); setTo(emptyEndpoint); setPreset(''); setSettings(defaultTraceSettings); clear()
      }}>クリア</button>
    </div>
  </form>
}
