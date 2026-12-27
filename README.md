# 0012-integrador-drones-ops: Centro de operaciones de drones

Ejercicio integrador del curso "¿Cómo funciona...?", nivel Avanzado. Une lo que
se vio en Twilio (0009), Slack (0010) y Zipline (0011) para mostrar lo que
ninguno muestra solo: **qué se rompe en las uniones**. El repo es autocontenido.

## Qué se construye

Una central que despacha entregas con drones, coordina al equipo en un canal y le
avisa al cliente por SMS. Los drones, los SMS y los teléfonos son simulados.

## Cómo correrlo

```bash
docker compose up
# Abrir http://localhost:3000
```

Si el 3000 está ocupado: `PORT=3100 docker compose up`. Para empezar de cero:
`docker compose down -v`.

## El caso difícil

1. Creá una entrega a Villa Urquiza y despachala. Al cliente le llega "está en camino".
2. Tocá **Cortar señal**. El dron sigue volando; a los 5 s el canal avisa.
3. Tocá **Devolver señal**. El dron manda todo lo atrasado y repite las últimas 5
   muestras. La entrega vuelve a "En vuelo".
4. Mirá el teléfono: sigue habiendo un solo "está en camino".

| Repetición | Por qué ocurre | Qué la frena |
|---|---|---|
| La misma muestra dos veces | el dron no sabe qué llegó | `fleet` descarta `seq <= last_seq` |
| El mismo evento dos veces | Kafka y el outbox entregan al menos una vez | `channel` descarta `version <= last_version` |
| **Otro evento, mismo aviso** | volver a `flying` es un cambio legítimo | `UNIQUE (delivery_id, kind)` |
| El mismo SMS enviado dos veces | `sms` muere entre enviar y anotarlo | el proveedor descarta por clave de idempotencia |

Así se ve la tercera fila, con un corte que termina antes de llegar a destino:

```mermaid
sequenceDiagram
    participant D as drones
    participant F as fleet
    participant C as channel
    participant S as sms
    actor P as Cliente

    Note over D,P: Los eventos viajan por Kafka
    F->>C: flying
    F->>S: flying
    S->>P: SMS "está en camino"

    Note over D: Cortar señal: sigue volando
    Note over F: 5 s sin telemetría
    F->>C: signal_lost
    Note over C: Abre la alerta
    F->>S: signal_lost
    Note over S: No es un aviso para el cliente

    Note over D: Devolver señal
    D->>F: Las últimas 5 muestras otra vez + las atrasadas
    Note over F: Descarta las repetidas (seq <= last_seq)<br/>Una muestra reciente prueba que hay señal
    F->>C: flying, con event_id y version nuevos
    Note over C: Resuelve la alerta
    F->>S: flying, con event_id y version nuevos
    Note over S: Ya existe (delivery_id, on_the_way)<br/>UNIQUE lo frena: no hay segundo SMS
```

La tercera fila es la lección: descartar por `event_id` no alcanza, porque el
segundo "en camino" no es un evento repetido.

Otras dos fallas para probar:

- **Apagar un módulo:** `docker compose stop sms`, seguí operando y después
  `docker compose start sms`. Se pone al día sin repetir avisos.
- **Proveedor caído:** tocá **Simular caída del proveedor** y despachá. Después de
  tres intentos, el canal pide llamar al cliente.

## Arquitectura

```mermaid
flowchart LR
    ui["frontend<br/>React + nginx"]

    subgraph modulos["Módulos"]
        drones
        fleet
        channel
        sms["sms<br/>+ proveedor simulado"]
    end

    subgraph pg["Postgres"]
        dbf[("fleet")]
        dbc[("channel")]
        dbs[("sms")]
    end

    ui -. "HTTP a los cuatro, WebSocket a channel" .-> modulos
    drones -. "HTTP: vuelos abiertos" .-> fleet

    drones == "telemetry.events" ==> fleet
    fleet == "delivery.status_changed" ==> channel
    fleet == "delivery.status_changed" ==> sms
    sms == "sms.failed" ==> channel

    fleet --- dbf
    channel --- dbc
    sms --- dbs
```

Flecha gruesa: evento por Kafka. Punteada: pedido directo. Línea simple: datos propios.

| Servicio | Hace | Datos propios |
|---|---|---|
| `fleet` | entregas, asignación, estados, corte de señal | esquema `fleet` |
| `drones` | simula los vuelos y emite telemetría | ninguno |
| `channel` | canal, presencia y WebSocket | esquema `channel` |
| `sms` | envíos, reintentos y proveedor simulado | esquema `sms` |
| `frontend` | nginx: sirve React y reparte por ruta | ninguno |

Hay un solo Postgres, pero cada módulo entra con un usuario que no puede leer las
tablas de los otros.

Para leer el código, empezá por `internal/contract`, seguí con
`internal/fleet/rules.go` y después `internal/sms/store.go`.

### Endpoints

| Ruta | Módulo |
|---|---|
| `GET /api/deliveries`, `POST /api/deliveries`, `POST /api/deliveries/{id}/dispatch` | `fleet` |
| `GET /api/drones`, `POST /api/drones/{id}/signal` | `drones` |
| `GET /api/messages`, `POST /api/messages`, `GET /ws?user=` | `channel` |
| `GET /api/sms`, `GET /api/sms/phone`, `POST /api/sms/provider` | `sms` |

## Decisiones

- [ADR-001: los cambios de una entrega se avisan por eventos](docs/adr/ADR-001-eventos-entre-modulos.md)
- [ADR-002: guardar el evento junto con el cambio (outbox)](docs/adr/ADR-002-outbox.md)
- [ADR-003: un solo aviso de cada tipo por entrega](docs/adr/ADR-003-idempotencia-por-clave-de-negocio.md)
- [ADR-004: qué dejamos afuera a propósito](docs/adr/ADR-004-fuera-de-alcance.md)

### Qué cambió al integrar

| Decisión anterior | Acá | Por qué |
|---|---|---|
| Sin outbox (0009, 0010, 0011) | Con outbox en `fleet` y `sms` | el evento perdido ya no es solo un reporte |
| El proveedor simulado no descarta repetidos (0009) | Descarta por clave | es lo único que cubre la muerte entre enviar y anotar |
| El backoff frena la cola (0009) | La espera se guarda en la base | un cliente con problemas no demora al resto |
| El simulador escribe el estado de la entrega (0011) | Solo emite telemetría; decide `fleet` | si no, no hay telemetría atrasada que manejar |
| Presencia en Redis (0010) | En memoria | hay una sola instancia y nada más usa Redis |

## Cómo probar

```bash
./scripts/test.sh    # tests de Go, con un Postgres descartable
./scripts/smoke.sh   # los casos del diseño contra el compose levantado (~2 min)
```

El smoke apaga y prende `sms`: no lo corras mientras usás la demo. Si cambiaste el
puerto, `PORT=3100 ./scripts/smoke.sh`.
