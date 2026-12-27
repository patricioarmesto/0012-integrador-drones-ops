import { useState, type FormEvent } from 'react'
import { Button, Column, Empty, ErrorText, field, request, useAction, usePoll } from './ui'

type Delivery = {
  id: number
  destination: string
  customer_phone: string
  status: string
  drone_id: string | null
  progress: number
}
type Drone = { id: string; connected: boolean }

// Los mismos nombres que internal/fleet/rules.go, que es quien valida.
const destinations = [
  ['Recoleta', 'Recoleta (2 km, 14 s)'],
  ['Caballito', 'Caballito (6 km, 38 s)'],
  ['Villa Urquiza', 'Villa Urquiza (10 km, 68 s)'],
  ['Quilmes', 'Quilmes (fuera de la zona)'],
]

const statuses: Record<string, [label: string, look: string]> = {
  queued: ['Esperando dron', 'bg-slate-100 text-slate-700'],
  assigned: ['Lista para despachar', 'bg-slate-100 text-slate-700'],
  flying: ['En vuelo', 'bg-sky-100 text-sky-900'],
  signal_lost: ['Sin señal', 'bg-amber-100 text-amber-900'],
  delivered: ['Entregada', 'bg-emerald-100 text-emerald-900'],
  failed: ['No entregada', 'bg-red-100 text-red-900'],
}

export function Fleet() {
  const deliveries = usePoll<Delivery[]>('/api/deliveries')
  const drones = usePoll<Drone[]>('/api/drones')
  return (
    <Column title="Flota" offline={deliveries.offline} aside={drones.offline ? 'Drones sin conexión' : undefined}>
      <NewDelivery onCreated={deliveries.refresh} />
      <ul className="min-h-0 flex-1 divide-y divide-slate-100 overflow-y-auto">
        {deliveries.data?.map((d) => (
          <Row
            key={d.id}
            delivery={d}
            drone={drones.offline ? undefined : drones.data?.find((x) => x.id === d.drone_id)}
            refresh={() => Promise.all([deliveries.refresh(), drones.refresh()])}
          />
        ))}
      </ul>
      {deliveries.data?.length === 0 && <Empty>Todavía no hay entregas. Creá la primera acá arriba.</Empty>}
    </Column>
  )
}

function NewDelivery({ onCreated }: { onCreated: () => Promise<void> }) {
  const [destination, setDestination] = useState('Villa Urquiza')
  const [phone, setPhone] = useState('+5491155550000')
  const { error, busy, run } = useAction()
  const submit = (e: FormEvent) => {
    e.preventDefault()
    run(async () => {
      await request('/api/deliveries', { destination, customer_phone: phone })
      await onCreated()
    })
  }
  return (
    <form onSubmit={submit} className="space-y-3 border-b border-slate-200 p-4">
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="text-sm font-medium">
          Destino
          <select className={`${field} mt-1 font-normal`} value={destination} onChange={(e) => setDestination(e.target.value)}>
            {destinations.map(([value, label]) => (
              <option key={value} value={value}>{label}</option>
            ))}
          </select>
        </label>
        <label className="text-sm font-medium">
          Teléfono del cliente
          <input className={`${field} mt-1 font-normal`} type="tel" required value={phone} onChange={(e) => setPhone(e.target.value)} />
        </label>
      </div>
      <Button primary disabled={busy}>Crear entrega</Button>
      <ErrorText>{error}</ErrorText>
    </form>
  )
}

function Row({ delivery: d, drone, refresh }: { delivery: Delivery; drone?: Drone; refresh: () => Promise<unknown> }) {
  const { error, busy, run } = useAction()
  const [label, look] = statuses[d.status] ?? [d.status, 'bg-slate-100 text-slate-700']
  const percent = Math.round(d.progress * 100)
  const act = (path: string, body: unknown) =>
    run(async () => {
      await request(path, body)
      await refresh()
    })
  return (
    <li className="space-y-2 p-4">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="font-medium">#{d.id} a {d.destination}</p>
          <p className="truncate text-sm text-slate-600">{[d.drone_id, d.customer_phone].filter(Boolean).join(' · ')}</p>
        </div>
        <span className={`shrink-0 rounded px-2 py-1 text-xs font-medium ${look}`}>{label}</span>
      </div>
      {['flying', 'signal_lost'].includes(d.status) && (
        <div role="progressbar" aria-label={`Avance de la entrega ${d.id}`} aria-valuenow={percent} aria-valuemin={0} aria-valuemax={100}
          className="h-2 overflow-hidden rounded-full bg-slate-200">
          <div className={`h-full origin-left transition-transform duration-1000 ease-linear motion-reduce:transition-none ${d.status === 'flying' ? 'bg-sky-600' : 'bg-amber-500'}`}
            style={{ transform: `scaleX(${d.progress})` }} />
        </div>
      )}
      <div className="flex flex-wrap gap-2 empty:hidden">
        {d.status === 'assigned' && (
          <Button primary disabled={busy} onClick={() => act(`/api/deliveries/${d.id}/dispatch`, {})}>Despachar</Button>
        )}
        {drone && ['assigned', 'flying', 'signal_lost'].includes(d.status) && (
          <Button disabled={busy} onClick={() => act(`/api/drones/${drone.id}/signal`, { connected: !drone.connected })}>
            {drone.connected ? 'Cortar señal' : 'Devolver señal'}
          </Button>
        )}
      </div>
      <ErrorText>{error}</ErrorText>
    </li>
  )
}
