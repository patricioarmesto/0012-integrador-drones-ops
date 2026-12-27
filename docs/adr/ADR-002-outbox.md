# ADR-002: guardar el evento junto con el cambio (outbox)

Estado: aceptado.

## El problema

Cuando una entrega despega, `fleet` hace dos cosas:

1. guarda en Postgres que la entrega está volando;
2. publica el evento en Kafka.

Son dos sistemas distintos, así que no hay forma de hacer las dos cosas a la vez. Si
el proceso muere justo entre la 1 y la 2, la entrega está volando pero nadie se
entera: el cliente no recibe su SMS y el canal no dice nada.

Invertir el orden tampoco sirve: se podría avisar un despegue que nunca se guardó.

En los ejercicios 0009, 0010 y 0011 se aceptó ese riesgo, porque perder un evento
solo atrasaba un reporte o un mensaje en vivo. Acá deja al cliente sin aviso.

## La decisión

Usar una **outbox**, una "bandeja de salida": una tabla donde se anotan los eventos
que falta publicar.

1. En una misma transacción de Postgres se guardan el cambio y el evento, este último
   en la tabla `outbox`. O quedan los dos, o no queda ninguno.
2. Cada 200 ms, una tarea del mismo módulo lee los eventos pendientes, los publica en
   Kafka y los marca como publicados.

Si uno falla, no se sigue con los siguientes: se reintenta en la próxima vuelta, para
que salgan en orden.

La usan los dos módulos que publican eventos de los que depende un aviso: `fleet` y
`sms`. `drones` no la necesita, porque puede volver a calcular y mandar sus muestras.

## Qué ganamos

Si el proceso muere en cualquier punto, el evento sigue anotado y sale cuando vuelve.

## Qué nos cuesta

- **Un evento puede salir dos veces**, si el proceso muere después de publicarlo y
  antes de marcarlo. Lo preferimos así: un repetido se puede descartar, uno perdido no
  se recupera. Cómo se descarta está en el
  [ADR-003](ADR-003-idempotencia-por-clave-de-negocio.md).
- Los avisos salen hasta 200 ms más tarde.
- La tabla crece sin límite. Con uso real habría que borrar lo ya publicado.
