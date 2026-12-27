import { createRoot } from 'react-dom/client'
import { Channel } from './Channel'
import { Fleet } from './Fleet'
import { Phone } from './Phone'
import './index.css'

// Tres columnas que no se conocen: cada una habla con su módulo y, si está
// caído, solo esa dice "sin conexión".
createRoot(document.getElementById('root')!).render(
  <div className="mx-auto flex max-w-screen-2xl flex-col p-4 lg:h-dvh">
    <h1 className="mb-4 text-xl font-semibold">Centro de operaciones de drones</h1>
    <main className="grid min-h-0 flex-1 gap-4 lg:grid-cols-[1.2fr_1.2fr_0.8fr]">
      <Fleet />
      <Channel />
      <Phone />
    </main>
  </div>,
)
