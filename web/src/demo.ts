/// <reference types="vite/client" />
import { createApi } from './api'

type Dispatch = (method: string, path: string, body: string, accept: string) => {
  status: number
  contentType: string
  body: string
}

type Runtime = typeof globalThis & {
  Go: new () => {
    importObject: WebAssembly.Imports
    run(instance: WebAssembly.Instance): Promise<void>
  }
  __astrolisDemoDispatch?: Dispatch
}

async function initialize(): Promise<Dispatch> {
  const runtime = globalThis as Runtime
  const base = import.meta.env.BASE_URL
  await new Promise<void>((resolve, reject) => {
    const script = document.createElement('script')
    script.src = base + 'wasm_exec.js'
    script.onload = () => resolve()
    script.onerror = () => reject(new Error('WASM ランタイムを読み込めませんでした。'))
    document.head.append(script)
  })

  const go = new runtime.Go()
  const response = await fetch(base + 'astrolis-demo.wasm')
  if (!response.ok) throw new Error('デモエンジンを読み込めませんでした。')
  const instantiate = async () => WebAssembly.instantiate(await response.arrayBuffer(), go.importObject)
  const { instance } = typeof WebAssembly.instantiateStreaming === 'function'
    ? await WebAssembly.instantiateStreaming(response.clone(), go.importObject).catch(instantiate)
    : await instantiate()
  const running = go.run(instance)
  const dispatch = runtime.__astrolisDemoDispatch
  if (!dispatch) {
    await running
    throw new Error('デモエンジンを起動できませんでした。')
  }
  return dispatch
}

export function createDemoApi() {
  let ready: Promise<Dispatch> | undefined
  async function request(path: string, options: RequestInit = {}) {
    options.signal?.throwIfAborted()
    const dispatch = await (ready ??= initialize())
    options.signal?.throwIfAborted()
    const accept = new Headers(options.headers).get('Accept') ?? ''
    const { status, contentType, body } = dispatch(options.method ?? 'GET', path,
      typeof options.body === 'string' ? options.body : '', accept)
    return new Response(status === 204 ? null : body, {
      status, headers: contentType ? { 'Content-Type': contentType } : undefined,
    })
  }

  const api = createApi(undefined, request)
  return {
    ...api,
    async resetDemo() {
      const response = await request('/demo/reset', { method: 'POST' })
      if (!response.ok) throw new Error('初期状態に戻せませんでした。')
    },
  }
}
