package channel

import (
	"context"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/contract"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/testdb"
)

var now = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

func setup(t *testing.T) (*Store, func(status string, version int) []string) {
	db := testdb.Open(t, "channel")
	if _, err := db.Exec(`DELETE FROM channel.messages; DELETE FROM channel.deliveries`); err != nil {
		t.Fatal(err)
	}
	s := &Store{DB: db}
	// Devuelve lo que saldría por WebSocket: "tipo" o "tipo resuelto".
	return s, func(status string, version int) []string {
		t.Helper()
		ms, err := s.StatusChanged(t.Context(), contract.StatusChanged{DeliveryID: 7, Version: version, Status: status,
			DroneID: "dron-1", Destination: "Recoleta", OccurredAt: now}, now)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, m := range ms {
			k := *m.Kind
			if m.ResolvedAt != nil {
				k += " resuelto"
			}
			out = append(out, k)
		}
		return out
	}
}

func TestAvisos(t *testing.T) {
	s, event := setup(t)
	for _, step := range []struct {
		status  string
		version int
		want    string
	}{
		{contract.Flying, 3, "flying"},
		{contract.Flying, 3, ""}, // Kafka lo repite
		{contract.SignalLost, 4, "signal_lost"},
		{contract.Flying, 5, "signal_lost resuelto"}, // vuelve: no hay un segundo "despegó"
		{contract.SignalLost, 4, ""},                 // viejo: no reabre la alerta
		{contract.SignalLost, 6, "signal_lost"},      // otro corte la reabre
		{"un_estado_nuevo", 7, ""},
		{contract.Delivered, 8, "signal_lost resuelto,delivered"}, // aterrizó sin señal
		{contract.Delivered, 8, ""},
	} {
		if got := strings.Join(event(step.status, step.version), ","); got != step.want {
			t.Errorf("v%d %s: salió %q, esperaba %q", step.version, step.status, got, step.want)
		}
	}
	ms, err := s.Recent(t.Context())
	if err != nil || len(ms) != 3 {
		t.Errorf("quedaron %d mensajes (err=%v), esperaba 3", len(ms), err)
	}
}

func TestFallanLosDosSMS(t *testing.T) {
	s, _ := setup(t)
	total := 0
	for _, kind := range []string{contract.OnTheWay, contract.Result, contract.Result} {
		ms, err := s.SMSFailed(t.Context(), contract.SMSFailed{DeliveryID: 7, Kind: kind, OccurredAt: now}, now)
		if err != nil {
			t.Fatal(err)
		}
		total += len(ms)
	}
	if total != 2 {
		t.Errorf("salieron %d avisos, esperaba uno por cada SMS", total)
	}
}

func TestPresenciaYMensajes(t *testing.T) {
	hub := NewHub()
	srv := httptest.NewServer(routes(nil, hub))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dial := func(user string) *websocket.Conn {
		t.Helper()
		c, _, err := websocket.Dial(ctx, srv.URL+"/ws?user="+user, nil)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	read := func(c *websocket.Conn) (e Event) {
		t.Helper()
		if err := wsjson.Read(ctx, c, &e); err != nil {
			t.Fatal(err)
		}
		return e
	}
	online := func(c *websocket.Conn, want ...string) {
		t.Helper()
		if e := read(c); e.Type != "presence" || !slices.Equal(e.Online, want) {
			t.Fatalf("llegó %+v, esperaba presencia de %v", e, want)
		}
	}
	ana := dial("ana")
	defer ana.CloseNow()
	if e := read(ana); e.Type != "ready" {
		t.Fatalf("lo primero fue %+v, esperaba ready", e)
	}
	online(ana, "ana")
	luis, luis2 := dial("luis"), (*websocket.Conn)(nil)
	online(ana, "ana", "luis")
	luis2 = dial("luis")
	online(ana, "ana", "luis")
	luis.CloseNow()
	online(ana, "ana", "luis") // le queda otra pestaña
	luis2.CloseNow()
	online(ana, "ana")
	hub.Broadcast([]Message{{ID: 9, Text: "hola"}})
	if e := read(ana); e.Message == nil || e.Message.ID != 9 {
		t.Fatalf("llegó %+v, esperaba el mensaje", e)
	}
}
