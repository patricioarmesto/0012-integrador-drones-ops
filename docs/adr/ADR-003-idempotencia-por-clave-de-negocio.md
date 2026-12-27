# ADR-003: un solo aviso de cada tipo por entrega

Estado: aceptado.

## El problema

El cliente no tiene que recibir dos veces "tu pedido está en camino". Parece fácil:
cada evento tiene un identificador (`event_id`), así que alcanzaría con descartar los
que ya se vieron. Pero no alcanza:

1. El dron despega. `fleet` publica "volando", con `event_id` A. Sale el SMS.
2. Se corta la señal. `fleet` publica "sin señal".
3. Vuelve la señal. `fleet` publica "volando" otra vez, con `event_id` B.

B no es una copia de A: es un evento nuevo y correcto, porque la entrega de verdad
volvió a "volando". Quien compare identificadores lo deja pasar y manda el segundo
SMS.

## La decisión

No preguntar "¿ya vi este evento?" sino **"¿ya le avisé esto al cliente?"**.

La tabla de `sms` tiene la regla `UNIQUE (delivery_id, kind)`: por cada entrega puede
haber un solo mensaje de cada tipo. Los tipos son "en camino" (`on_the_way`) y
"resultado" (`result`). Cuando llega el evento B, la base ya tiene el "en camino" de
esa entrega y no agrega otro.

A esto se le dice *idempotencia por clave de negocio*: procesar algo dos veces deja el
mismo resultado que procesarlo una, y lo repetido se reconoce por lo que significa
(entrega + tipo de aviso), no por un identificador técnico.

Ese es el caso difícil, pero hay otras tres repeticiones. Cada una se frena donde se
la puede reconocer:

| Qué se repite | Ejemplo | Quién lo frena |
|---|---|---|
| Una muestra del dron | Al volver la señal repite las últimas 5 | `fleet`: ignora las que tienen un número (`seq`) que ya pasó |
| El mismo evento | Kafka entrega A dos veces | `channel`: ignora las versiones que ya vio. `sms`: la misma regla `UNIQUE` |
| **Otro evento, mismo aviso** | A y B, el caso de arriba | `sms` y `channel`: `UNIQUE (delivery_id, kind)` |
| El envío de un SMS | `sms` muere después de enviarlo y antes de anotarlo | El proveedor: recibe siempre la misma clave para ese SMS e ignora el segundo |

## Qué ganamos

La regla la cumple la base de datos. Aunque el código tenga un error, no puede haber
dos mensajes del mismo tipo para una entrega.

## Qué nos cuesta

- Hay que decidir qué cuenta como "el mismo aviso". Por ejemplo, si la señal se corta
  dos veces en un viaje, el canal reabre la alerta que ya tenía en vez de crear otra.
- **Queda un caso sin cubrir.** Si `sms` estuvo caído y al volver lee juntos el
  despegue y la llegada, saltea el "en camino", que ya no sirve. Pero para eso espera
  solo 1 s: si la llegada se lee más tarde, el cliente puede recibir los dos SMS casi
  juntos.
