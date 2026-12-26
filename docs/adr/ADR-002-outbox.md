# ADR-002: outbox

Estado: aceptado.

## Contexto

En 0009, 0010 y 0011 perder un evento atrasaba un reporte o un mensaje en vivo.
Acá dejaría al cliente sin su SMS y al canal con otra versión de los hechos.
Guardar en Postgres y publicar en Kafka son dos escrituras: el proceso puede
morir entre una y otra.

## Decisión

`fleet` y `sms` guardan el evento en su tabla `outbox`, en la misma transacción
que el cambio. Un ciclo de 200 ms publica los pendientes por `id` y los marca. Si
uno falla, no sigue con los siguientes.

## Consecuencias

Un evento nunca se pierde, pero puede salir dos veces si el proceso muere entre
publicar y marcar: lo resuelve quien consume (ADR-003). Suma hasta 200 ms de
demora. La tabla no se limpia; con uso real habría que borrar lo publicado.
