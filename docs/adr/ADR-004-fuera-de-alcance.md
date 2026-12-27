# ADR-004: qué dejamos afuera a propósito

Estado: aceptado.

## El problema

Este ejercicio existe para mostrar qué se rompe al unir tres módulos. Si además
incluyera todo lo que tendría un sistema real, ese tema quedaría tapado.

## La decisión

Dejar afuera lo que no ayuda a ver ese problema.

**Ya se vio en otro ejercicio:**

| Tema | Dónde verlo |
|---|---|
| Mapa, batería y varios hubs | 0011 |
| Varios canales y búsqueda | 0010 |
| Límite de envíos y firma del webhook | 0009 |

**Haría falta en producción:**

| Qué falta | Qué pasa hoy |
|---|---|
| Autenticación | Cualquiera elige su nombre y puede despachar |
| Varias copias de cada servicio | Hay una sola. Con más, habría que compartir quién está conectado y evitar que dos publiquen la misma outbox a la vez |
| Apartar los eventos ilegibles (*Dead Letter Topic*) | Se anotan en el log y se saltean |
| Que Kafka procese cada evento una sola vez (*Exactly-Once*) | Puede repetirlos; los módulos lo toleran ([ADR-003](ADR-003-idempotencia-por-clave-de-negocio.md)) |
| Validar la forma de los eventos (*Schema Registry*) | Cada módulo ignora los campos que no conoce |
| Monitoreo | No hay métricas, trazas ni alertas |

## Qué nos cuesta

Dos fallas que se pueden ver en la demo y no son errores a corregir:

- **Un SMS puede quedar en "enviado" para siempre.** El proveedor simulado confirma la
  entrega una sola vez; si esa confirmación se pierde, no la repite.
- **Si `fleet` muere de golpe, por un rato no detecta cortes de señal.** Kafka puede
  tardar hasta 30 s en volver a mandarle datos. Mientras tanto `fleet` espera, hasta
  40 s, para no culpar al dron por un silencio que no es suyo.
