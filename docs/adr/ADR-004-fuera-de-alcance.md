# ADR-004: qué queda fuera de alcance a propósito

Estado: aceptado.

## Contexto

El tema es qué se rompe al unir tres módulos. Repetir lo que cada uno ya mostró
por separado lo taparía.

## Decisión

| Tema | Qué haría falta en producción |
|---|---|
| Mapa, batería y varios hubs | Ver 0011 |
| Varios canales y búsqueda | Ver 0010 |
| Rate limit y firma del webhook | Ver 0009 |
| Autenticación | Hoy cualquiera elige su nombre y despacha |
| Varias instancias o particiones | Presencia compartida y un solo publicador del outbox por vez |
| Dead Letter Topic | Apartar los eventos ilegibles, que hoy se anotan y se saltean |
| Exactly-Once y Schema Registry | Hoy: al menos una vez, con consumidores que toleran repetidos y campos nuevos |
| Monitoreo | Métricas, trazas y alertas |

## Consecuencias

El proveedor simulado manda el acuse una sola vez: si se pierde, el SMS queda en
`sent`. Tras una muerte brusca de `fleet`, Kafka tarda hasta 30 s en devolverle la
partición; en ese tiempo no se detectan cortes de señal (el límite es de 40 s).
