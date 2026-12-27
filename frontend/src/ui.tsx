import { useCallback, useEffect, useRef, useState, type ButtonHTMLAttributes, type ReactNode } from 'react'

export async function request<T>(path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    signal: AbortSignal.timeout(4000),
    ...(body !== undefined && {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  })
  if (!res.ok) {
    const detail = await res.json().catch(() => null)
    throw new Error(detail?.error ?? 'El servicio no responde. Probá de nuevo en unos segundos.')
  }
  return res.json()
}

// usePoll pide path cada segundo. Conserva el último dato bueno: si el módulo se
// cae se sigue viendo lo que había, con el cartel de "sin conexión".
export function usePoll<T>(path: string) {
  const [data, setData] = useState<T>()
  const [offline, setOffline] = useState(false)
  const latest = useRef(0)
  const refresh = useCallback(async () => {
    const mine = ++latest.current
    try {
      const next = await request<T>(path)
      if (mine !== latest.current) return // ya salió un pedido más nuevo
      setData(next)
      setOffline(false)
    } catch {
      if (mine === latest.current) setOffline(true)
    }
  }, [path])
  useEffect(() => {
    let timer: number
    let stopped = false
    // Espera la respuesta antes de volver a pedir: un módulo lento no acumula.
    const loop = async () => {
      await refresh()
      if (!stopped) timer = window.setTimeout(loop, 1000)
    }
    loop()
    return () => {
      stopped = true
      clearTimeout(timer)
    }
  }, [refresh])
  return { data, offline, refresh }
}

// useAction corre algo que puede fallar y guarda el error para mostrarlo.
export function useAction() {
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const run = async (fn: () => Promise<unknown>) => {
    setBusy(true)
    setError('')
    try {
      await fn()
      return true
    } catch (e) {
      setError(e instanceof Error && e.name === 'Error' ? e.message : 'No hay conexión con el servicio.')
      return false
    } finally {
      setBusy(false)
    }
  }
  return { error, busy, run }
}

export const time = (iso: string) => new Date(iso).toLocaleTimeString('es-AR', { hour12: false })

export function Column({ title, offline, aside, children }: { title: string; offline: boolean; aside?: ReactNode; children: ReactNode }) {
  return (
    <section aria-label={title} className="flex min-h-0 min-w-0 flex-col rounded-xl border border-slate-200 bg-white">
      <header className="flex min-h-14 items-center justify-between gap-3 border-b border-slate-200 px-4 py-2">
        <h2 className="font-semibold">{title}</h2>
        <div role="status" className="min-w-0 truncate text-sm text-slate-600">
          {offline ? <span className="rounded bg-red-100 px-2 py-1 font-medium text-red-800">Sin conexión</span> : aside}
        </div>
      </header>
      {children}
    </section>
  )
}

export function Button({ primary, ...props }: { primary?: boolean } & ButtonHTMLAttributes<HTMLButtonElement>) {
  const look = primary
    ? 'bg-sky-700 text-white hover:bg-sky-800'
    : 'border border-slate-300 bg-white text-slate-800 hover:bg-slate-50'
  return (
    <button
      {...props}
      className={`min-h-9 shrink-0 rounded-lg px-3 text-sm font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-sky-700 disabled:cursor-not-allowed disabled:opacity-50 ${look}`}
    />
  )
}

export const field =
  'min-h-9 w-full min-w-0 rounded-lg border border-slate-300 bg-white px-3 text-sm focus-visible:outline focus-visible:outline-2 focus-visible:outline-sky-700'

export const ErrorText = ({ children }: { children: string }) =>
  children ? <p role="alert" className="text-sm text-red-700">{children}</p> : null

export const Empty = ({ children }: { children: ReactNode }) => <p className="p-4 text-sm text-slate-600">{children}</p>
