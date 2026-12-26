#!/usr/bin/env bash
# Recorre los casos del diseño contra el compose levantado (unos 2 minutos).
# Actúa por la misma puerta que el navegador. Para verificar mira la base con el
# superusuario: es el único que puede ver los tres esquemas a la vez, y por eso
# puede comparar lo que cree cada módulo.
#
# Apaga y prende sms, y simula la caída del proveedor: no usarlo a la vez que la demo.
set -euo pipefail
cd "$(dirname "$0")/.."
BASE=${BASE:-http://127.0.0.1:${PORT:-3000}}

fail() { echo "FALLÓ: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
post() { curl -sf -m 10 -H 'Content-Type: application/json' -d "$2" "$BASE$1"; }
q() { docker compose exec -T postgres psql -U postgres -d ops -Atc "$1"; }
wait_for() { # segundos, esperado, consulta
  local got
  for _ in $(seq $(($1 * 2))); do got=$(q "$3"); [ "$got" = "$2" ] && return 0; sleep 0.5; done
  fail "esperaba '$2' y quedó '$got': $3"
}
expect() { local got; got=$(q "$3"); [ "$got" = "$2" ] || fail "$1: esperaba '$2', hay '$got'"; }

create() { post /api/deliveries "{\"destination\":\"$1\",\"customer_phone\":\"+5491155550000\"}" | sed 's/.*"id":\([0-9]*\).*/\1/'; }
reach() { wait_for "$3" "$2" "SELECT status FROM fleet.deliveries WHERE id = $1"; } # id estado segundos
dispatch() { reach "$1" assigned 90; post "/api/deliveries/$1/dispatch" '' >/dev/null || fail "no pude despachar $1"; }
signal() { post "/api/drones/$(q "SELECT drone_id FROM fleet.deliveries WHERE id = $1")/signal" "{\"connected\":$2}" >/dev/null; }
history() { echo "SELECT string_agg(payload->>'status', ' ' ORDER BY id) FROM fleet.outbox WHERE key = '$1'"; }
phone() { echo "SELECT count(*) FROM sms.provider_received r JOIN sms.messages m ON m.id::text = r.idempotency_key WHERE m.delivery_id = $1 AND m.kind = '$2'"; }
notices() { echo "SELECT count(*) FROM channel.messages WHERE delivery_id = $1 AND kind = '$2'"; }
sms() { echo "SELECT status FROM sms.messages WHERE delivery_id = $1 AND kind = '$2'"; }

# Pase lo que pase, dejar todo prendido.
restore() { docker compose start sms >/dev/null 2>&1 || true; post /api/sms/provider '{"down":false}' >/dev/null 2>&1 || true; }
trap restore EXIT

for _ in $(seq 60); do
  up=0
  for p in deliveries drones messages sms; do curl -sf -m 3 "$BASE/api/$p" >/dev/null && up=$((up + 1)); done
  [ $up = 4 ] && break
  sleep 1
done
[ "$up" = 4 ] || fail "en $BASE no responden los cuatro módulos"
post /api/sms/provider '{"down":false}' >/dev/null
for d in 1 2 3; do post "/api/drones/dron-$d/signal" '{"connected":true}' >/dev/null; done

code() { curl -s -m 5 -o /dev/null -w '%{http_code}' "$@"; }
[ "$(code -d '{"destination":"Marte","customer_phone":"+5491155550000"}' "$BASE/api/deliveries")" = 400 ] || fail "destino inválido"
[ "$(code -d '' "$BASE/api/deliveries/999999999/dispatch")" = 404 ] || fail "despachar algo inexistente"
[ "$(code "$BASE/internal/flights")" = 404 ] || fail "nginx expone /internal"
[ "$(code -d '{}' "$BASE/webhooks/sms")" = 404 ] || fail "nginx expone /webhooks"
ok "errores de la API y rutas internas cerradas"

normal() {
  dispatch "$1"; reach "$1" delivered 40
  wait_for 10 "queued assigned flying delivered" "$(history "$1")"
  wait_for 10 1 "$(phone "$1" result)"
  ok "1. entrega normal (#$1)"
}
out_of_zone() {
  reach "$1" failed 60
  wait_for 10 1 "$(phone "$1" result)"
  ok "   fuera de la zona: failed y el cliente se entera (#$1)"
}
short_cut() {
  dispatch "$1"; sleep 5; signal "$1" false; reach "$1" signal_lost 15; signal "$1" true
  reach "$1" flying 10; reach "$1" delivered 60
  wait_for 10 1 "$(phone "$1" result)"
  expect "corte corto" "queued assigned flying signal_lost flying delivered" "$(history "$1")"
  expect "SMS en camino" 1 "$(phone "$1" on_the_way)"
  ok "2. corte corto: volvió a flying y hay un solo 'en camino' (#$1)"
}
long_cut() {
  dispatch "$1"; sleep 5; signal "$1" false; reach "$1" signal_lost 15; sleep 32; signal "$1" true
  reach "$1" delivered 10
  wait_for 10 1 "$(notices "$1" delivered)"
  expect "corte largo" "queued assigned flying signal_lost delivered" "$(history "$1")"
  expect "alertas abiertas" 0 "SELECT count(*) FROM channel.messages WHERE delivery_id = $1 AND kind = 'signal_lost' AND resolved_at IS NULL"
  ok "3. corte largo: aterrizó sin señal, un aviso y alerta resuelta (#$1)"
}
sms_off_long() {
  reach "$1" delivered 60
  wait_for 10 1 "$(phone "$1" result)"
  [ "$(q "$(phone "$1" on_the_way)")" -le 1 ] || fail "dos 'en camino' en #$1"
  ok "4. sms volvió a mitad del vuelo: llegó el resultado (#$1)"
}
sms_off_short() {
  wait_for 10 1 "$(phone "$1" result)"
  wait_for 5 skipped "$(sms "$1" on_the_way)" # espera 1 s antes de decidir
  expect "'en camino' tardío" 0 "$(phone "$1" on_the_way)"
  ok "6. sms volvió después del viaje: llegó solo el resultado (#$1)"
}

# Corre varios casos a la vez, uno por dron, y falla si falla alguno.
together() { local p; for p in "$@"; do wait "$p" || exit 1; done; }

ids=()
for to in Caballito Caballito Recoleta; do ids+=("$(create "$to")"); done
short_cut "${ids[0]}" & a=$!
long_cut "${ids[1]}" & b=$!
normal "${ids[2]}" & c=$!
together $a $b $c

long=$(create Caballito); short=$(create Recoleta); out=$(create Quilmes)
reach "$long" assigned 10; reach "$short" assigned 10; reach "$out" assigned 10
docker compose stop sms >/dev/null 2>&1
dispatch "$long"; dispatch "$short"; dispatch "$out"
reach "$short" delivered 25 # fleet sigue andando con sms apagado
docker compose start sms >/dev/null 2>&1
sms_off_long "$long" & a=$!
sms_off_short "$short" & b=$!
out_of_zone "$out" & c=$!
together $a $b $c
ids+=("$long" "$short" "$out")

post /api/sms/provider '{"down":true}' >/dev/null
down=$(create Recoleta); dispatch "$down"; reach "$down" delivered 40
wait_for 15 1 "$(notices "$down" sms_failed_result)"
expect "aviso de 'en camino' fallido" 1 "$(notices "$down" sms_failed_on_the_way)"
expect "SMS recibidos" 0 "$(phone "$down" result)"
post /api/sms/provider '{"down":false}' >/dev/null
ok "5. proveedor caído: el canal pide llamar al cliente (#$down)"
ids+=("$down")

# Los tres módulos tienen que contar la misma historia.
for id in "${ids[@]}"; do
  final=$(q "SELECT status FROM fleet.deliveries WHERE id = $id")
  expect "#$id: aviso final en el canal" 1 "$(notices "$id" "$final")"
  expect "#$id: avisos de despegue" 1 "$(notices "$id" flying)"
  expect "#$id: resultado en el teléfono o pedido de llamar" 1 \
    "SELECT ($(phone "$id" result)) + ($(notices "$id" sms_failed_result))"
done
ok "las tres partes coinciden en ${#ids[@]} entregas"
