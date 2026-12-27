import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Button, Column, Empty, ErrorText, field, request, time, useAction } from './ui'

type Message = {
  id: number
  user: string
  text: string
  kind: string | null
  occurred_at: string
  resolved_at: string | null
  created_at: string
}
type Event = { type: string; message?: Message; online?: string[] }

function useChannel(user: string) {
  const [messages, setMessages] = useState<Map<number, Message>>(new Map())
  const [online, setOnline] = useState<string[]>([])
  const [offline, setOffline] = useState(false)
  useEffect(() => {
    if (!user) return
    let stopped = false
    let socket: WebSocket
    let retry: number
    const connect = () => {
      // Lo que llegó en vivo por ESTA conexión. Le gana al historial, que pudo
      // salir de la base un instante antes de un cambio.
      const live = new Map<number, Message>()
      const ws = new WebSocket(`${location.origin.replace('http', 'ws')}/ws?user=${encodeURIComponent(user)}`)
      socket = ws
      ws.onmessage = async (raw) => {
        const e: Event = JSON.parse(raw.data)
        if (e.type === 'presence') setOnline(e.online ?? [])
        if (e.type === 'message' && e.message) {
          const m = e.message
          live.set(m.id, m)
          setMessages((old) => new Map(old).set(m.id, m))
        }
        if (e.type === 'ready') {
          try {
            const history = await request<Message[]>('/api/messages')
            if (stopped) return
            setMessages(new Map([...history.map((m) => [m.id, m] as const), ...live]))
            setOffline(false)
          } catch {
            ws.close() // sin historial no sirve: se reconecta y vuelve a pedirlo
          }
        }
      }
      ws.onclose = () => {
        if (stopped) return
        setOffline(true)
        setOnline([])
        retry = window.setTimeout(connect, 1000)
      }
    }
    connect()
    return () => {
      stopped = true
      clearTimeout(retry)
      socket.close()
    }
  }, [user])
  return { messages: [...messages.values()].sort((a, b) => a.id - b.id), online, offline }
}

export function Channel() {
  // sessionStorage y no localStorage: dos pestañas pueden ser dos personas.
  const [user, setUser] = useState(() => sessionStorage.getItem('user') ?? '')
  const { messages, online, offline } = useChannel(user)
  const join = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const name = String(new FormData(e.currentTarget).get('user')).trim()
    if (!name) return
    sessionStorage.setItem('user', name)
    setUser(name)
  }
  return (
    <Column title="#operaciones" offline={offline} aside={online.length > 0 && `En línea: ${online.join(', ')}`}>
      {user ? (
        <>
          <Messages messages={messages} />
          <Composer user={user} />
        </>
      ) : (
        <form onSubmit={join} className="space-y-3 p-4">
          <label className="block text-sm font-medium">
            Tu nombre
            <input name="user" className={`${field} mt-1 font-normal`} required maxLength={30} autoComplete="off" />
          </label>
          <Button primary>Entrar al canal</Button>
          <p className="text-sm text-slate-600">Para simular a otra persona, abrí otra pestaña y usá otro nombre.</p>
        </form>
      )}
    </Column>
  )
}

function Messages({ messages }: { messages: Message[] }) {
  const list = useRef<HTMLOListElement>(null)
  const atEnd = useRef(true)
  const last = messages.at(-1)?.id
  // Solo sigue el final si ya estaba ahí: a quien está leyendo no se lo mueve.
  useEffect(() => {
    if (atEnd.current && list.current) list.current.scrollTop = list.current.scrollHeight
  }, [last])
  if (messages.length === 0) return <div className="flex-1"><Empty>Sin mensajes. Los avisos de las entregas aparecen acá.</Empty></div>
  return (
    <ol ref={list} role="log" aria-label="Mensajes" tabIndex={0}
      onScroll={(e) => {
        const el = e.currentTarget
        atEnd.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40
      }}
      className="max-h-[60dvh] min-h-0 flex-1 space-y-3 overflow-y-auto p-4 lg:max-h-none">
      {messages.map((m) => <Item key={m.id} message={m} />)}
    </ol>
  )
}

function Item({ message: m }: { message: Message }) {
  const alert = m.kind === 'signal_lost' && !m.resolved_at
  const urgent = m.kind?.startsWith('sms_failed')
  const box = urgent ? 'bg-red-50 px-3 py-2 text-red-900' : alert ? 'bg-amber-50 px-3 py-2 text-amber-900' : ''
  // Con un módulo caído o un dron sin señal, el aviso llega tarde. Las dos horas
  // evitan leer como nuevo algo que ya pasó.
  const late = Date.parse(m.created_at) - Date.parse(m.occurred_at) > 5000
  return (
    <li className={`rounded-lg text-sm ${box}`}>
      <p className="text-xs text-slate-600">
        <span className="font-semibold text-slate-900">{m.user}</span>{' '}
        {late ? `pasó ${time(m.occurred_at)}, se supo ${time(m.created_at)}` : time(m.created_at)}
      </p>
      <p className="break-words">
        {m.text}
        {m.kind === 'signal_lost' && m.resolved_at && <span className="font-medium text-emerald-800"> Resuelto {time(m.resolved_at)}.</span>}
      </p>
    </li>
  )
}

function Composer({ user }: { user: string }) {
  const [text, setText] = useState('')
  const { error, busy, run } = useAction()
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    // Si falla, el texto queda en la caja para reintentar.
    if (text.trim() && (await run(() => request('/api/messages', { user, text })))) setText('')
  }
  return (
    <form onSubmit={submit} className="space-y-2 border-t border-slate-200 p-4">
      <div className="flex gap-2">
        <input aria-label="Mensaje" placeholder={`Escribir como ${user}`} className={field} value={text} maxLength={500} autoComplete="off"
          onChange={(e) => setText(e.target.value)} />
        <Button primary disabled={busy}>Enviar</Button>
      </div>
      <ErrorText>{error}</ErrorText>
    </form>
  )
}
