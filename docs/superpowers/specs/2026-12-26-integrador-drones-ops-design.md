# Diseño: 0012-integrador-drones-ops — Centro de operaciones de drones

> Registro histórico: es lo que se diseñó antes de construir. Cómo es hoy está en el [README](../../../README.md); el porqué de cada decisión, en los [ADRs](../../adr/).

Curso "¿Cómo funciona...?", nivel Avanzado (integrador). Une 0009-twilio, 0010-slack y 0011-zipline.

## Intención
Que quien cursa vea qué se rompe en las uniones: tres módulos que por separado andan bien
pueden, juntos, avisarle dos veces al mismo cliente.

## Metas, no-metas, anti-metas
- Meta: `docker compose up` desde un clon limpio y la demo en http://localhost:3000. El caso difícil se provoca con un botón.
- Meta: apagar un módulo no frena a los otros, y al volver se pone al día sin repetir avisos.
- No-metas (fuera de alcance a propósito): lo ya visto en los tres ejercicios (mapa, batería y varios hubs; varios canales
  y búsqueda; rate limit y firma del webhook), integraciones con los productos originales, Schema Registry, Exactly-Once,
  DLT, varias particiones o instancias por servicio, autenticación, monitoreo de producción.
- Anti-meta: que un módulo lea las tablas de otro "porque es la misma base".

## Restricciones
Go, TypeScript + React + Vite + Tailwind, Postgres, Kafka (KRaft), Docker Compose.
Sin Redis: la presencia sale de los WebSockets abiertos en la única instancia de `channel`.
Sin ClickHouse: no hay reportes.
Misma estructura que 0011: `cmd/`, `internal/`, `db/`, `deploy/`, `frontend/`, `scripts/`, `docs/adr/`.
Repo autocontenido: de 0009, 0010 y 0011 se reutilizan los conceptos, no el código. Todo se escribe para este proyecto.
Comentarios didácticos en español rioplatense que expliquen el porqué.

## Enfoques
1. La flota llama por HTTP al canal y al SMS: corto, pero si uno está caído la flota tiene que acordarse de reintentar.
2. Un orquestador que ordena cada paso: útil si hubiera un orden que respetar entre canal y SMS, y no lo hay.
3. **La flota publica y cada módulo consume por su cuenta (elegido, es lo que pide la ficha).**

## Servicios
Un módulo Go, un Dockerfile, cuatro binarios.

| Servicio | Hace | Datos propios |
|---|---|---|
| `fleet` | entregas, asignación, estados, corte de señal | esquema `fleet` |
| `drones` | simula los drones: emite telemetría y puede perder señal | ninguno, en memoria |
| `channel` | canal `#operaciones`, presencia, WebSocket | esquema `channel` |
| `sms` | envío con reintentos, acuse y proveedor simulado | esquema `sms` |
| `frontend` | nginx: sirve React y reenvía por ruta. Único puerto publicado: 3000 | — |

Más `postgres`, `kafka` y `kafka-init` (crea los topics, 1 partición).
Un solo Postgres, pero cada módulo entra con su usuario y solo tiene permisos sobre su esquema: la separación la garantiza la base.
Entre módulos solo se comparte `internal/contract`, con los eventos.

`drones` hace de hardware externo: pide a `fleet` los vuelos abiertos por HTTP (`GET /internal/flights`, no expuesto por nginx)
cada segundo. Si `fleet` no contesta, sigue con la última lista.

## Contratos

| Topic | Publica | Consume | Clave |
|---|---|---|---|
| `telemetry.events` | `drones` | `fleet` | `delivery_id` |
| `delivery.status_changed` | `fleet` | `channel`, `sms` (un grupo cada uno) | `delivery_id` |
| `sms.failed` | `sms` | `channel` | `delivery_id` |

- Telemetría: `{delivery_id, drone_id, seq, lat, lng, occurred_at}`. `seq` = segundos enteros desde el despegue.
- Cambio de estado: `{event_id, delivery_id, version, status, drone_id, destination, customer_phone, occurred_at}`.
  `version` crece de a uno por entrega. `occurred_at` es cuándo pasó, no cuándo nos enteramos.
- SMS fallido: `{event_id, delivery_id, kind, occurred_at}`.

El teléfono viaja en el evento para que `sms` no tenga que consultar a `fleet`. El costo es un dato personal en el log de Kafka;
acá los teléfonos son inventados.
Quien consume ignora los campos y estados que no conoce.

## Estados de la entrega
`queued → assigned → flying ⇄ signal_lost`, y desde `flying` o `signal_lost` a `delivered | failed`, que son finales.

- `queued → assigned`: cada 2 s, la entrega más vieja toma un dron libre. Hay un hub (Centro) y 3 drones.
- `assigned → flying`: botón **Despachar**.
- `flying → signal_lost`: 5 s sin recibir telemetría, contados desde `COALESCE(last_seen_at, took_off_at)`: un dron que
  despega sin señal no manda ni la primera muestra. Después de arrancar, `fleet` empieza a controlar 5 s después de leer la
  primera muestra, o a los 40 s si no llega ninguna: tras una caída brusca Kafka puede demorar en reasignar la partición, y no hay
  que culpar al dron por eso.
- `signal_lost → flying`: llega una muestra con menos de 5 s de antigüedad. Una muestra vieja no prueba que haya señal ahora.
- `→ delivered`: muestra en el destino. `→ failed`: muestra fuera del rectángulo de CABA.
  En los dos casos el dron vuelve a quedar libre.

Vuelo en línea recta a 150 m/s, como en 0011.

## El caso difícil
1. Una entrega está `flying`; el cliente ya recibió "tu pedido está en camino".
2. Se corta la señal con el botón. El dron sigue volando. A los 5 s: `signal_lost` y un aviso en el canal.
3. Vuelve la señal. `drones` manda todo lo atrasado y, además, repite las últimas 5 muestras que ya había mandado.
4. Según cuánto duró el corte, la entrega vuelve a `flying` o pasa directo a `delivered`.

Dónde aparece el duplicado y qué lo frena:

| Repetición | Por qué ocurre | Defensa |
|---|---|---|
| La misma muestra dos veces | el dron no sabe qué llegó | `fleet` descarta `seq <= last_seq` (arranca en -1, porque la primera muestra es la 0), con la fila de la entrega bloqueada |
| El mismo evento dos veces | Kafka y el outbox entregan al menos una vez | `channel` descarta `version <= last_version`; en `sms` alcanza la clave de abajo |
| **Otro evento, mismo aviso** | volver a `flying` es un cambio legítimo, con `event_id` y `version` nuevos | clave de negocio: `UNIQUE (delivery_id, kind)` |
| El mismo SMS enviado dos veces | `sms` muere entre enviar y anotarlo | el proveedor descarta por clave de idempotencia, que es el id del mensaje |

La tercera fila es la lección: descartar por `event_id` no alcanza, porque el segundo "en camino" no es un evento repetido.

## Outbox
En 0009, 0010 y 0011 perder un evento atrasaba un reporte o un mensaje en vivo. Acá dejaría al cliente sin su SMS y al canal con otra verdad.
Por eso `fleet` y `sms` guardan el evento en una tabla `outbox` de su esquema, en la misma transacción que el cambio.
Un ciclo de 200 ms publica los pendientes por orden de `id` y los marca; si falla uno, no sigue con los siguientes.
Si muere entre publicar y marcar, el evento sale dos veces: lo resuelven los consumidores.

## Consumo
Los dos consumidores guardan en Postgres y recién después confirman el offset.

**`channel`.** En una transacción: compara la versión, actualiza `last_version` y escribe el aviso. Luego lo manda por WebSocket.
- Un mensaje por `(delivery_id, kind)`, donde `kind` es el estado, `sms_failed_on_the_way` o `sms_failed_result`: si fallan los dos SMS,
  el equipo se entera de los dos.
- Volver a `flying` no crea un mensaje: marca el de `signal_lost` como resuelto. También lo resuelven `delivered` y `failed`,
  porque un corte largo termina sin pasar por `flying`. Otro corte en la misma entrega lo reabre.
- Si el aviso llega más de 5 s tarde, muestra las dos horas: cuándo pasó y cuándo se supo.

**`sms`.** Dos avisos posibles por entrega: `on_the_way` (con `flying`) y `result` (con `delivered` o `failed`).
- El consumidor solo inserta en `queued`. Otro ciclo envía, con 3 intentos y esperas de 1 s y 2 s guardadas en `next_attempt_at`:
  un SMS que espera no frena a los demás.
- Un `on_the_way` de más de 30 s se guarda como `skipped` y no se envía: si `sms` estuvo caído,
  avisar "en camino" después de la entrega confunde. `result` se envía siempre.
- Los 30 s no alcanzan en un viaje corto, que dura menos. Por eso, antes de cada intento, un `on_the_way` pasa a `skipped`
  si ya existe el `result` de esa entrega. El primer intento de `on_the_way` espera 1 s, para que al volver de una caída
  el consumidor llegue a leer el final. Reduce el riesgo, no lo elimina: si el final se lee más tarde, salen los dos.
- El proveedor simulado vive en el mismo binario, con su propia tabla, y manda el acuse por HTTP a `/webhooks/sms`,
  que nginx no expone. Estados: `queued → sent → delivered`, o `failed` si se agotan los intentos.
  El acuse puede llegar antes de que se anote `sent`: se acepta desde `queued` o `sent`, y `sent` solo se anota si sigue en `queued`.

## Compensación
Un SMS no se puede "deshacer" y la entrega ya ocurrió: no hay rollback posible entre módulos. Si `sms` agota los intentos,
publica `sms.failed` y el canal le pide al equipo que llame al cliente. La entrega no cambia de estado.

## API
- `fleet`: `GET /api/deliveries` (últimas 50, con posición y avance), `POST /api/deliveries` `{destination, customer_phone}` → 201
  o 400, `POST /api/deliveries/{id}/dispatch` → 404 si no existe, 409 si no está `assigned`.
- `drones`: `GET /api/drones`, `POST /api/drones/{id}/signal` `{connected}`.
- `channel`: `GET /api/messages`, `POST /api/messages` `{user, text}` → 201 o 400, `GET /ws?user=` (mensajes y presencia).
- `sms`: `GET /api/sms`, `GET /api/sms/phone` (lo que recibió el proveedor), `POST /api/sms/provider` `{down}`.
- Todos: `GET /health`.

Los destinos son una lista fija de cuatro: tres dentro de CABA, uno a unos 2 km (viaje corto), otro a más de 5 km para que haya tiempo de cortar la señal,
y uno fuera de la zona para ver un `failed`.

## Datos
- `fleet.drones(id, status)`; `fleet.deliveries(id, destination, customer_phone, status, version, drone_id, took_off_at,
  last_seq, last_lat, last_lng, last_seen_at, created_at)`; `fleet.outbox(id, topic, key, payload, published_at)`.
- `channel.deliveries(delivery_id, last_version)`; `channel.messages(id, author, text, delivery_id, kind, occurred_at, resolved_at,
  created_at)`, con `UNIQUE (delivery_id, kind)`; los mensajes de personas llevan ambos en `NULL`.
- `sms.messages(id, delivery_id, kind, phone, body, status, attempts, next_attempt_at, created_at)`, con `UNIQUE (delivery_id, kind)`;
  `sms.provider_received(idempotency_key, phone, body, received_at)`; `sms.outbox`.

`last_seen_at` es la hora de llegada de la última muestra, no la de emisión.

## Frontend
Una pantalla con tres columnas: **Flota** (formulario, entregas con barra de avance, botones Despachar y Cortar señal),
**#operaciones** (mensajes, presencia, caja de texto) y **Teléfono del cliente** (los SMS que recibió el proveedor y el botón
para simular su caída). Cada columna carga por separado: si un módulo está caído, solo la suya dice "sin conexión".
Flota y teléfono se refrescan cada 1 s; el canal, por WebSocket, y al reconectar vuelve a pedir el historial.

## Pruebas
- Tests de Go para las transiciones, el descarte por `seq` y `version`, el vencimiento de `on_the_way`, su descarte si ya hay `result`, el acuse adelantado,
  el despegue sin señal y los reintentos.
- `scripts/smoke.sh`, contra el compose:
  1. Entrega normal de punta a punta.
  2. Corte corto: vuelve a `flying` y hay un solo "en camino".
  3. Corte largo: aterriza sin señal, hay un solo aviso de entrega y la alerta de señal queda resuelta.
  4. `sms` apagado durante una entrega y vuelto a prender: llega `result`, y `on_the_way` una vez o ninguna.
  5. Proveedor caído: el canal pide llamar al cliente.
  6. `sms` apagado menos de 30 s, en un viaje corto que termina antes de que vuelva: llega solo `result`.
- Al final compara las tres partes: por cada entrega terminada, un aviso final en el canal y un `result` en el teléfono.
  La excepción es la del paso 5, que tiene `sms_failed_result` en lugar del SMS.

## Documentación
README con las secciones de los anteriores y la tabla del caso difícil. ADRs: `ADR-001-eventos-entre-modulos`,
`ADR-002-outbox`, `ADR-003-idempotencia-por-clave-de-negocio`, `ADR-004-fuera-de-alcance`.

## Cierre del ciclo: qué cambió al integrar

| Decisión anterior | Acá | Por qué |
|---|---|---|
| Sin outbox (0009, 0010, 0011) | Con outbox en `fleet` y `sms` | el evento perdido ya no es solo un reporte |
| El proveedor simulado no descarta repetidos (0009, ADR-002) | Descarta por clave | es lo único que cubre la muerte entre enviar y anotar |
| El backoff frena la cola (0009, ADR-002) | Espera en la base | un cliente con problemas no demora al resto |
| El simulador escribe el estado de la entrega (0011) | Solo emite telemetría; decide `fleet` | si no, no hay telemetría atrasada que manejar |
| Presencia en Redis (0010, ADR-002) | En memoria | hay una sola instancia y nada más usa Redis |

Al terminar se revisan los ADRs de los tres repos y se corrigen los que hayan quedado ambiguos.

## Queda para quien construye
Nombres de paquetes internos, detalles visuales, coordenadas exactas de los destinos y versiones de librerías (las de 0011 como base).
