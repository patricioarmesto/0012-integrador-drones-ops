package fleet

import (
	"testing"
	"time"

	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/contract"
)

var now = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

func sample(seq int, p Point, age time.Duration) contract.Telemetry {
	return contract.Telemetry{Seq: seq, Lat: p.Lat, Lng: p.Lng, OccurredAt: now.Add(-age)}
}

func TestApply(t *testing.T) {
	midway, dest := Point{-34.59, -58.43}, Destinations["Villa Urquiza"]
	outside := Destinations["Quilmes"]
	for _, c := range []struct {
		name, status string
		lastSeq      int
		sample       contract.Telemetry
		accepted     bool
		want         string
	}{
		{"la primera muestra es la 0", contract.Flying, -1, sample(0, Hub, 0), true, contract.Flying},
		{"repetida", contract.Flying, 10, sample(10, midway, 0), false, contract.Flying},
		{"más vieja que la última", contract.Flying, 10, sample(7, midway, 0), false, contract.Flying},
		{"repetida en el destino", contract.Flying, 10, sample(10, dest, 0), false, contract.Flying},
		{"vuelve la señal", contract.SignalLost, 10, sample(11, midway, time.Second), true, contract.Flying},
		{"atrasada: no prueba que haya señal", contract.SignalLost, 10, sample(11, midway, 5*time.Second), true, contract.SignalLost},
		{"atrasada en vuelo: no la corta", contract.Flying, 10, sample(11, midway, time.Minute), true, contract.Flying},
		{"aterrizó sin señal", contract.SignalLost, 10, sample(68, dest, time.Minute), true, contract.Delivered},
		{"llega", contract.Flying, 67, sample(68, dest, 0), true, contract.Delivered},
		{"sale de la zona", contract.Flying, 30, sample(31, outside, 0), true, contract.Failed},
		{"sale de la zona sin señal", contract.SignalLost, 30, sample(31, outside, time.Minute), true, contract.Failed},
		{"final: no se mueve", contract.Delivered, 68, sample(69, midway, 0), false, contract.Delivered},
		{"todavía no despegó", contract.Assigned, -1, sample(0, Hub, 0), false, contract.Assigned},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := Delivery{Destination: "Villa Urquiza", Status: c.status, LastSeq: c.lastSeq}
			if got := d.Apply(c.sample, now); got != c.accepted || d.Status != c.want {
				t.Errorf("aceptada=%v estado=%s, esperaba %v %s", got, d.Status, c.accepted, c.want)
			}
			if !c.accepted && (d.LastSeq != c.lastSeq || d.LastSeenAt != nil) {
				t.Error("una muestra descartada no puede contar como señal")
			}
		})
	}
}

func TestDestinos(t *testing.T) {
	for name, p := range Destinations {
		if inZone(p) != (name != "Quilmes") {
			t.Errorf("%s del lado equivocado de la zona", name)
		}
	}
	if d := distance(Hub, Destinations["Recoleta"]); d > 2500 {
		t.Errorf("Recoleta está a %.0f m: ya no es el viaje corto", d)
	}
	if d := distance(Hub, Destinations["Villa Urquiza"]); d < 5000 {
		t.Errorf("Villa Urquiza está a %.0f m: no da tiempo a cortar la señal", d)
	}
}
