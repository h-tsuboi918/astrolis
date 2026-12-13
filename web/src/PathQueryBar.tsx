import { useId, useState, type FormEvent } from 'react'
import type { SnapshotExport, TraceRequest } from './contracts'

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
    <datalist id={id}>{addresses.map(ip => <option key={ip.logicalKey} value={ip.address}>{ip.dnsName || ip.logicalKey}</option>)}</datalist>
  </fieldset>
}

export function PathQueryBar({ snapshot, from, to, setFrom, setTo, run, clear, busy, report }: {
  snapshot: SnapshotExport; from: Endpoint; to: Endpoint
  setFrom: (value: Endpoint) => void; setTo: (value: Endpoint) => void
  run: (query: TraceRequest) => void; clear: () => void; busy: boolean; report: (error: unknown) => void
}) {
  const [protocol, setProtocol] = useState<TraceRequest['protocol']>('tcp')
  const [port, setPort] = useState('443')
  const [preset, setPreset] = useState('')
  const ids = snapshot.resourceIds.addressSpaces ?? {}

  function submit(event: FormEvent) {
    event.preventDefault()
    try {
      const src = parseEndpoint(from.address)
      const dst = parseEndpoint(to.address)
      run({ srcSpaceId: from.spaceId, srcIp: src.ip, srcPort: src.port, dstSpaceId: to.spaceId,
        dstIp: dst.ip, dstPort: dst.port ?? (protocol === 'icmp' || !port ? undefined : Number(port)),
        protocol, autoResolveAlias: true })
    } catch (error) {
      report(error)
    }
  }

  return <form className="path-bar" aria-label="通信経路の解析" onSubmit={submit}>
    <EndpointField label="From" value={from} snapshot={snapshot} change={setFrom} />
    <span className="path-arrow" aria-hidden="true">→</span>
    <EndpointField label="To" value={to} snapshot={snapshot} change={setTo} />
    <label>プロトコル<select value={protocol} onChange={event => setProtocol(event.target.value as TraceRequest['protocol'])}>
      <option value="tcp">TCP</option><option value="udp">UDP</option><option value="icmp">ICMP</option>
    </select></label>
    <label>宛先ポート<input className="port mono" type="number" min={0} max={65535} value={port}
      disabled={protocol === 'icmp'} onChange={event => setPort(event.target.value)} /></label>
    <label>代表経路<select value={preset} onChange={event => {
      const value = event.target.value
      setPreset(value)
      if (!value) return
      const example = presets[Number(value)]
      setFrom({ spaceId: ids[example.from], address: example.src })
      setTo({ spaceId: ids[example.to], address: example.dst })
      setProtocol('tcp')
      setPort('443')
    }}>
      <option value="">経路を選択</option>
      {presets.map((example, index) => <option key={example.label} value={index}
        disabled={!ids[example.from] || !ids[example.to]}>{example.label}</option>)}
    </select></label>
    <div className="path-actions">
      <button className="primary" disabled={busy}>{busy ? '解析中…' : '経路を解析'}</button>
      <button type="button" onClick={() => {
        setFrom(emptyEndpoint); setTo(emptyEndpoint); setPreset(''); setPort('443'); setProtocol('tcp'); clear()
      }}>クリア</button>
    </div>
  </form>
}
