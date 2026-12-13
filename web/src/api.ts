import { resourceGroups, type Identity, type Layout, type LookupResult, type Problem,
  type Resource, type ResourceGroup, type Snapshot, type SnapshotExport, type TopologyView,
  type TraceRequest, type TraceResult, type ViewKind, type Workspace } from './contracts'

export function createApi(
  csrfToken?: string,
  transport = (path: string, options: RequestInit) => fetch('/api/v1' + path, options),
) {
  async function request(path: string, options: RequestInit = {}) {
    const headers = new Headers(options.headers)
    if (options.method && options.method !== 'GET' && csrfToken) {
      headers.set('X-CSRF-Token', csrfToken)
    }
    const response = await transport(path, { ...options, headers, credentials: 'same-origin' })
    if (!response.ok) {
      const problem: Partial<Problem> | null = await response.json().catch(() => null)
      throw new Error(problem?.detail || `要求に失敗しました（HTTP ${response.status}）。`)
    }
    return response
  }

  async function json<T>(path: string, options?: RequestInit): Promise<T> {
    return (await request(path, options)).json()
  }

  function write(method: string, body: object): RequestInit {
    return { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }
  }

  const workspacePath = (id: string) => `/workspaces/${encodeURIComponent(id)}`

  return {
    identity: () => json<Identity>('/auth/me'),
    logout: () => request('/auth/logout', { method: 'POST' }),
    workspaces: () => json<Workspace[]>('/workspaces'),
    snapshots: (id: string, signal?: AbortSignal) =>
      json<Snapshot[]>(workspacePath(id) + '/snapshots', { signal }),
    createSnapshot: (id: string, body: { name: string; kind: Snapshot['kind']; baseSnapshotId: string }) =>
      json<Snapshot>(workspacePath(id) + '/snapshots', write('POST', body)),
    snapshot(workspaceId: string, snapshotId: string) {
      const base = workspacePath(workspaceId) + '/snapshots/' + encodeURIComponent(snapshotId)
      const resourcePath = (group: ResourceGroup, id?: string) =>
        base + '/' + resourceGroups[group].path + (id ? '/' + encodeURIComponent(id) : '')
      return {
        document: (signal?: AbortSignal) =>
          json<SnapshotExport>(base + '/export', { headers: { Accept: 'application/json' }, signal }),
        view: (kind: ViewKind, signal?: AbortSignal) => json<TopologyView>(base + '/views/' + kind, { signal }),
        layout: (kind: ViewKind, body: Layout) => request(base + '/views/' + kind + '/layout', write('PUT', body)),
        lookup: (ip: string, signal?: AbortSignal) =>
          json<LookupResult>(base + '/ipam/lookup?' + new URLSearchParams({ ip }), { signal }),
        trace: (body: TraceRequest, signal?: AbortSignal) =>
          json<TraceResult>(base + '/simulate/trace', { ...write('POST', body), signal }),
        exportYaml: async () => (await request(base + '/export', { headers: { Accept: 'application/yaml' } })).text(),
        importYaml: (body: string) =>
          request(base + '/import', { method: 'POST', headers: { 'Content-Type': 'application/yaml' }, body }),
        saveResource: <G extends ResourceGroup>(group: G, body: object, id?: string) =>
          json<Resource<G>>(resourcePath(group, id), write(id ? 'PATCH' : 'POST', body)),
        deleteResource: (group: ResourceGroup, id: string) =>
          request(resourcePath(group, id), { method: 'DELETE' }),
      }
    },
  }
}

export type SnapshotApi = ReturnType<ReturnType<typeof createApi>['snapshot']>
export const errorText = (error: unknown) =>
  error instanceof Error && !(error instanceof TypeError) ? error.message : 'サーバーと通信できませんでした。'
