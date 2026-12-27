# ADR-001: los cambios de una entrega se avisan por eventos

Estado: aceptado.

## El problema

Cuando un dron despega, tienen que enterarse dos módulos: `channel`, para avisarle
al equipo, y `sms`, para avisarle al cliente. ¿Cómo se lo cuenta `fleet`, que es
quien maneja las entregas?

La dificultad es que cualquiera de los dos puede estar caído en ese momento, y eso
no tendría que frenar el despegue ni perder el aviso.

## Opciones

| Opción | Problema |
|---|---|
| `fleet` llama por HTTP a cada módulo | Si `sms` está caído, `fleet` tiene que recordar qué le debe y reintentar |
| Un módulo coordinador llama a cada uno en orden | Suma una pieza para ordenar pasos que no necesitan orden: da igual quién avisa primero |
| **`fleet` publica un evento en Kafka y cada módulo lo lee (elegida)** | Los módulos se enteran un poco después |

## La decisión

`fleet` publica el evento `delivery.status_changed` ("la entrega 7 está volando") y
no sabe quién lo lee. `channel` y `sms` lo leen por separado, cada uno a su ritmo.

Para que sean independientes de verdad:

- De las entregas, lo único que comparten es la forma de los eventos, en
  `internal/contract`. Ni tablas ni reglas de negocio.
- Usan el mismo Postgres, pero cada módulo entra con un usuario que solo puede ver
  sus propias tablas.

Hay una sola llamada directa entre módulos: `drones` le pregunta a `fleet` por HTTP qué
vuelos hay abiertos. Ahí no se pierde nada si falla: pregunta de nuevo al segundo
siguiente y, mientras tanto, sigue con la última lista.

## Qué ganamos

Si `sms` se apaga, la flota y el canal siguen andando. Los eventos quedan guardados
en Kafka y `sms` los lee cuando vuelve.

## Qué nos cuesta

- Por un rato, los módulos pueden mostrar cosas distintas: la entrega ya figura
  "volando" y el canal todavía no lo dijo.
- Un evento puede llegar dos veces. Cómo se resuelve está en el
  [ADR-003](ADR-003-idempotencia-por-clave-de-negocio.md).
- El teléfono del cliente viaja en el evento, para que `sms` no tenga que pedírselo
  a `fleet`. Es un dato personal que queda guardado en Kafka; acá se acepta porque
  los teléfonos son inventados.
