# ADR-001: eventos entre módulos

Estado: aceptado.

## Contexto

Un cambio en una entrega le interesa al canal y al SMS. Los dos pueden estar
caídos, y ninguno necesita esperar al otro.

## Decisión

`fleet` publica `delivery.status_changed` y cada módulo lo consume con su propio
grupo. Lo único compartido es `internal/contract`. Cada módulo entra a Postgres
con un usuario que solo ve su esquema.

Se descartaron las llamadas HTTP desde `fleet` (tendría que acordarse de
reintentar con quien esté caído) y un orquestador (no hay un orden que respetar
entre el canal y el SMS).

## Consecuencias

Apagar un módulo no frena a los otros y al volver se pone al día. A cambio, los
módulos pueden no coincidir por un rato, y quien consume tiene que tolerar
repetidos. El teléfono viaja en el evento para que `sms` no consulte a `fleet`:
es un dato personal en el log de Kafka, aceptable acá porque es inventado.
