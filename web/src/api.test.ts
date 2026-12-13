import { afterEach, expect, it, vi } from 'vitest'
import { createApi } from './api'

afterEach(() => vi.unstubAllGlobals())

it('GET の YAML 書き出しと CSRF ヘッダ付き YAML 取込を区別する', async () => {
  const fetch = vi.fn()
    .mockResolvedValueOnce(new Response('kind: NetworkSnapshot'))
    .mockResolvedValueOnce(new Response(null, { status: 204 }))
  vi.stubGlobal('fetch', fetch)
  const api = createApi('test-csrf').snapshot('workspace', 'snapshot')
  const yaml = await api.exportYaml()
  await api.importYaml(yaml)
  const [[exportUrl, exportOptions], [importUrl, importOptions]] = fetch.mock.calls
  expect(exportUrl).toBe('/api/v1/workspaces/workspace/snapshots/snapshot/export')
  expect(exportOptions.headers.get('Accept')).toBe('application/yaml')
  expect(exportOptions.headers.has('X-CSRF-Token')).toBe(false)
  expect(importUrl).toBe('/api/v1/workspaces/workspace/snapshots/snapshot/import')
  expect(importOptions.method).toBe('POST')
  expect(importOptions.headers.get('X-CSRF-Token')).toBe('test-csrf')
  expect(importOptions.body).toBe('kind: NetworkSnapshot')
})
