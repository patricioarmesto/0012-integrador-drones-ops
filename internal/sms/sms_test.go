package sms

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/contract"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/platform"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/testdb"
)

var now = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

func at(sec int) time.Time { return now.Add(time.Duration(sec) * time.Second) }

type env struct {
	*Store
	p *Provider
	t *testing.T
}

func setup(t *testing.T) env {
	db := testdb.Open(t, "sms")
	if _, err := db.Exec(`DELETE FROM sms.messages; DELETE FROM sms.outbox; DELETE FROM sms.provider_received`); err != nil {
		t.Fatal(err)
	}
	return env{&Store{DB: db, Outbox: &platform.Outbox{DB: db, Table: "sms.outbox"}}, &Provider{DB: db}, t}
}

func (e env) event(status string, version int, occurred, arrives time.Time) {
	e.t.Helper()
	if err := e.Enqueue(e.t.Context(), contract.StatusChanged{EventID: contract.NewEventID(), DeliveryID: 7, Version: version,
		Status: status, Destination: "Recoleta", CustomerPhone: "+5491100000000", OccurredAt: occurred}, arrives); err != nil {
		e.t.Fatal(err)
	}
}

func (e env) send(now time.Time) {
	e.t.Helper()
	if err := e.SendDue(e.t.Context(), now, func(ctx context.Context, m Message) error {
		return e.p.Accept(ctx, m.Key(), m.To, m.Body)
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e env) expect(kind, status string, attempts int) {
	e.t.Helper()
	var s string
	var n int
	if err := e.DB.QueryRow(`SELECT status, attempts FROM sms.messages WHERE kind = $1`, kind).Scan(&s, &n); err != nil {
		e.t.Fatal(err)
	}
	if s != status || n != attempts {
		e.t.Errorf("%s: %s con %d intentos, esperaba %s con %d", kind, s, n, status, attempts)
	}
}

func (e env) count(query string, want int) {
	e.t.Helper()
	var n int
	if err := e.DB.QueryRow(query).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	if n != want {
		e.t.Errorf("%s = %d, esperaba %d", query, n, want)
	}
}

const received = `SELECT count(*) FROM sms.provider_received`

func TestUnSoloEnCaminoAunqueVuelvaAFlying(t *testing.T) {
	e := setup(t)
	e.event(contract.Flying, 3, at(0), at(0))
	e.send(at(0)) // todavía espera
	e.count(received, 0)
	e.send(at(1))
	e.event(contract.SignalLost, 4, at(10), at(10))
	e.event(contract.Flying, 5, at(12), at(12)) // otro evento, mismo aviso
	e.send(at(14))
	e.count(received, 1)
	e.expect(contract.OnTheWay, "sent", 1)
}

func TestEnCaminoViejo(t *testing.T) {
	e := setup(t)
	e.event(contract.Flying, 3, at(0), at(31))
	e.expect(contract.OnTheWay, "skipped", 0)
}

func TestEnCaminoConViajeTerminado(t *testing.T) {
	e := setup(t)
	// sms estuvo caído 20 s y el viaje duró 14: el límite de 30 s no lo frena.
	e.event(contract.Flying, 3, at(0), at(20))
	e.event(contract.Delivered, 4, at(14), at(20))
	e.send(at(22))
	e.expect(contract.OnTheWay, "skipped", 0)
	e.expect(contract.Result, "sent", 1)
	e.count(received, 1)
}

func TestReintentosYFalla(t *testing.T) {
	e := setup(t)
	e.p.Down.Store(true)
	e.event(contract.Delivered, 4, at(0), at(0))
	e.send(at(0))
	e.send(at(0)) // no le toca todavía
	e.expect(contract.Result, "queued", 1)
	e.send(at(1))
	e.send(at(2))
	e.expect(contract.Result, "queued", 2)
	e.send(at(3))
	e.expect(contract.Result, "failed", 3)
	e.send(at(60))
	e.count(`SELECT count(*) FROM sms.outbox WHERE topic = 'sms.failed' AND payload->>'kind' = 'result'`, 1)
}

func TestSeRecuperaEnElSegundoIntento(t *testing.T) {
	e := setup(t)
	e.p.Down.Store(true)
	e.event(contract.Failed, 4, at(0), at(0))
	e.send(at(0))
	e.p.Down.Store(false)
	e.send(at(1))
	e.expect(contract.Result, "sent", 2)
	e.count(`SELECT count(*) FROM sms.outbox`, 0)
}

func TestMuereEntreEnviarYAnotar(t *testing.T) {
	e := setup(t)
	e.event(contract.Delivered, 4, at(0), at(0))
	// El proveedor lo recibe, pero acá nunca se entera y vuelve a enviar.
	_ = e.SendDue(t.Context(), at(0), func(ctx context.Context, m Message) error {
		if err := e.p.Accept(ctx, m.Key(), m.To, m.Body); err != nil {
			t.Fatal(err)
		}
		return errors.New("se cortó antes de la respuesta")
	})
	e.send(at(1))
	e.count(received, 1)
	e.expect(contract.Result, "sent", 2)
}

func TestAcuseAdelantado(t *testing.T) {
	e := setup(t)
	e.event(contract.Delivered, 4, at(0), at(0))
	if err := e.SendDue(t.Context(), at(0), func(ctx context.Context, m Message) error {
		return e.Acknowledge(ctx, m.ID) // llega antes de que se anote "sent"
	}); err != nil {
		t.Fatal(err)
	}
	e.expect(contract.Result, "delivered", 1)
}
