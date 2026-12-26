package fleet

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/contract"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/platform"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/testdb"
)

func newStore(t *testing.T) *Store {
	db := testdb.Open(t, "fleet")
	if _, err := db.Exec(`DELETE FROM fleet.deliveries; DELETE FROM fleet.outbox; UPDATE fleet.drones SET status = 'free'`); err != nil {
		t.Fatal(err)
	}
	return &Store{DB: db, Outbox: &platform.Outbox{DB: db, Table: "fleet.outbox"}}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// events devuelve "versión:estado" de cada evento anunciado de una entrega.
func events(t *testing.T, s *Store, id int64) string {
	t.Helper()
	var got string
	must(t, s.DB.QueryRow(`SELECT coalesce(string_agg((payload->>'version') || ':' || (payload->>'status'), ' ' ORDER BY id), '')
		FROM fleet.outbox WHERE key = $1`, fmt.Sprint(id)).Scan(&got))
	return got
}

func fly(t *testing.T, s *Store, ctx context.Context) Delivery {
	t.Helper()
	d, err := s.Create(ctx, "Villa Urquiza", "+5491100000000", now)
	must(t, err)
	must(t, s.Assign(ctx, now))
	d, err = s.Dispatch(ctx, d.ID, now)
	must(t, err)
	return d
}

func TestCorteCorto(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	d := fly(t, s, ctx)
	send := func(seq int, p Point, at, arrives time.Time) {
		t.Helper()
		must(t, s.Sample(ctx, contract.Telemetry{DeliveryID: d.ID, Seq: seq, Lat: p.Lat, Lng: p.Lng, OccurredAt: at}, arrives))
	}
	at := func(sec int) time.Time { return now.Add(time.Duration(sec) * time.Second) }

	send(0, Hub, at(0), at(0))
	must(t, s.LoseSignal(ctx, at(4)))
	must(t, s.LoseSignal(ctx, at(5)))
	must(t, s.LoseSignal(ctx, at(6))) // ya está perdida: no se anuncia de nuevo
	for _, seq := range []int{0, 1, 2, 7, 8, 7, 8} {
		send(seq, Hub, at(seq), at(8))
	}
	dest := Destinations["Villa Urquiza"]
	send(68, dest, at(68), at(68))
	send(68, dest, at(68), at(69))

	const want = "1:queued 2:assigned 3:flying 4:signal_lost 5:flying 6:delivered"
	if got := events(t, s, d.ID); got != want {
		t.Errorf("eventos:\n %s\nesperaba:\n %s", got, want)
	}
	var free int
	must(t, s.DB.QueryRow(`SELECT count(*) FROM fleet.drones WHERE status = 'free'`).Scan(&free))
	if free != 3 {
		t.Errorf("quedaron %d drones libres, esperaba 3", free)
	}
}

func TestDespegueSinSenal(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	d := fly(t, s, ctx)
	must(t, s.LoseSignal(ctx, now.Add(5*time.Second)))
	if got := events(t, s, d.ID); got != "1:queued 2:assigned 3:flying 4:signal_lost" {
		t.Errorf("eventos: %s", got)
	}
}

func TestAsignacionYDespacho(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	var ids []int64
	for range 4 {
		d, err := s.Create(ctx, "Recoleta", "+5491100000000", now)
		must(t, err)
		ids = append(ids, d.ID)
	}
	must(t, s.Assign(ctx, now))
	if got := events(t, s, ids[3]); got != "1:queued" {
		t.Errorf("con 3 drones, la cuarta tenía que esperar: %s", got)
	}
	if _, err := s.Dispatch(ctx, ids[3], now); !errors.Is(err, ErrNotAssigned) {
		t.Errorf("despachar sin dron: %v", err)
	}
	if _, err := s.Dispatch(ctx, -1, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("despachar algo inexistente: %v", err)
	}
	if _, err := s.Dispatch(ctx, ids[0], now); err != nil {
		t.Error(err)
	}
	if _, err := s.Dispatch(ctx, ids[0], now); !errors.Is(err, ErrNotAssigned) {
		t.Errorf("despachar dos veces: %v", err)
	}
}
