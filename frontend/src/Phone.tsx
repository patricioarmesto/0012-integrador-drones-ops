import { Button, Column, Empty, ErrorText, request, time, useAction, usePoll } from './ui'

type Inbox = { provider_down: boolean; messages: { to: string; body: string; received_at: string }[] }

// Muestra lo que recibió el proveedor, no lo que sms cree haber mandado: es la
// única forma de ver un duplicado.
export function Phone() {
  const { data, offline, refresh } = usePoll<Inbox>('/api/sms/phone')
  const { error, busy, run } = useAction()
  const down = data?.provider_down ?? false
  return (
    <Column title="Teléfono del cliente" offline={offline}>
      <div className="space-y-2 border-b border-slate-200 p-4">
        <p className="text-sm text-slate-600">
          {down ? 'El proveedor de SMS está caído: los envíos fallan.' : 'El proveedor de SMS funciona.'}
        </p>
        <Button disabled={busy || !data || offline}
          onClick={() => run(async () => {
            await request('/api/sms/provider', { down: !down })
            await refresh()
          })}>
          {down ? 'Recuperar proveedor' : 'Simular caída del proveedor'}
        </Button>
        <ErrorText>{error}</ErrorText>
      </div>
      <ul className="min-h-0 flex-1 space-y-3 overflow-y-auto p-4">
        {data?.messages.map((m, i) => (
          <li key={data.messages.length - i} className="rounded-2xl rounded-bl-sm bg-slate-100 px-3 py-2 text-sm">
            <p className="break-words">{m.body}</p>
            <p className="mt-1 text-xs text-slate-600">{m.to} · {time(m.received_at)}</p>
          </li>
        ))}
      </ul>
      {data?.messages.length === 0 && <Empty>Todavía no llegó ningún SMS.</Empty>}
    </Column>
  )
}
