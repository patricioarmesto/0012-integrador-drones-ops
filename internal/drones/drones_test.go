package drones

import (
	"slices"
	"testing"
	"time"

	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/contract"
)

var takeoff = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

func seqs(ts []contract.Telemetry) (out []int) {
	for _, t := range ts {
		out = append(out, t.Seq)
	}
	return out
}

func TestCorteYRegreso(t *testing.T) {
	f := NewFleet()
	to := Point{-34.5875, -58.3930}
	flights := []Flight{{DeliveryID: 1, DroneID: "dron-1", From: Point{-34.6037, -58.3816}, To: to, TookOffAt: takeoff}}
	steps := flights[0].steps()
	f.SetFlights(flights)
	expect := func(sec int, accepted bool, want ...int) []contract.Telemetry {
		t.Helper()
		got := f.Pending(takeoff.Add(time.Duration(sec) * time.Second))
		if !slices.Equal(seqs(got), want) {
			t.Fatalf("a los %d s: %v, esperaba %v", sec, seqs(got), want)
		}
		if accepted {
			f.Sent(got)
		}
		f.SetFlights(flights) // refrescar la lista no borra lo enviado
		return got
	}
	expect(0, true, 0)
	expect(1, false, 1) // Kafka no lo aceptó...
	expect(2, true, 1, 2)
	expect(7, true, 3, 4, 5, 6, 7) // un tick lento no saltea muestras

	f.SetSignal("dron-1", false)
	expect(9, true)
	f.SetSignal("dron-1", true)
	got := expect(10, true, 3, 4, 5, 6, 7, 8, 9, 10)
	if at := got[5].OccurredAt; !at.Equal(takeoff.Add(8 * time.Second)) {
		t.Errorf("la muestra atrasada dice %v: tiene que llevar la hora en que ocurrió", at)
	}
	expect(11, true, 11) // repite una sola vez

	// Corte largo: al volver ya aterrizó, y no hay muestras después del destino.
	f.SetSignal("dron-1", false)
	f.SetSignal("dron-1", true)
	all := f.Pending(takeoff.Add(time.Hour))
	last := all[len(all)-1]
	if last.Seq != steps || last.Lat != to.Lat || last.Lng != to.Lng {
		t.Errorf("la última muestra es %+v, esperaba el destino en %d", last, steps)
	}
	if f.SetSignal("dron-9", false) {
		t.Error("aceptó un dron que no existe")
	}
}
