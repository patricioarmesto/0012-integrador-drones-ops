# ADR-003: idempotencia por clave de negocio

Estado: aceptado.

## Contexto

Cuando vuelve la señal, la entrega pasa otra vez a `flying`. Es un cambio
legítimo, con `event_id` y `version` nuevos. Descartar eventos repetidos no lo
frena, y el cliente recibiría dos veces "tu pedido está en camino".

## Decisión

Cada repetición se frena donde se la puede reconocer:

| Repetición | Defensa |
|---|---|
| La misma muestra | `fleet` descarta `seq <= last_seq` |
| El mismo evento | `channel` descarta `version <= last_version` |
| Otro evento, mismo aviso | `UNIQUE (delivery_id, kind)` en `sms` y en `channel` |
| El mismo SMS enviado dos veces | el proveedor descarta por clave de idempotencia |

## Consecuencias

La regla está en la base y vale aunque haya un error en el código que consume. A
cambio, hay que decidir qué cuenta como "el mismo aviso": un segundo corte en la
misma entrega reabre la alerta en vez de crear otra.

Queda un caso sin cubrir. Si `sms` vuelve de una caída y lee el final del viaje
más de 1 s después de leer el despegue, el cliente recibe los dos avisos juntos.
