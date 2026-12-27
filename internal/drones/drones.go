// Package drones hace de hardware: vuela en línea recta y cuenta dónde está. No
// decide nada sobre la entrega; ni siquiera sabe si llegó a tiempo.
package drones

import (
	"math"
	"sync"
	"time"

	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/contract"
)

const (
	speed = 150.0 // m/s: mucho más que un dron real, para que la demo se pueda mirar
	// Al volver la señal se repiten las últimas muestras ya enviadas: el dron no
	// sabe cuáles llegaron. De acá salen los duplicados del caso difícil.
	repeated = 5
)

var ids = []string{"dron-1", "dron-2", "dron-3"}

type Point struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// Flight es la respuesta de fleet a GET /internal/flights. Se declara acá y no
// se importa de fleet: lo compartido es el JSON, no el código.
type Flight struct {
	DeliveryID int64     `json:"delivery_id"`
	DroneID    string    `json:"drone_id"`
	From       Point     `json:"from"`
	To         Point     `json:"to"`
	TookOffAt  time.Time `json:"took_off_at"`
}

// steps: cuántos segundos dura el vuelo.
func (f Flight) steps() int {
	const perDegree = 111_195
	dy := (f.To.Lat - f.From.Lat) * perDegree
	dx := (f.To.Lng - f.From.Lng) * perDegree * math.Cos(f.From.Lat*math.Pi/180)
	return max(1, int(math.Ceil(math.Hypot(dx, dy)/speed)))
}

// sample calcula la muestra número seq. La posición sale solo del origen, el
// destino y el tiempo: por eso no hace falta guardar lo atrasado, se vuelve a
// calcular, y si el proceso se reinicia el vuelo sigue donde corresponde.
func (f Flight) sample(seq int) contract.Telemetry {
	pos, steps := f.To, f.steps()
	if seq < steps {
		k := float64(seq) / float64(steps)
		pos = Point{f.From.Lat + (f.To.Lat-f.From.Lat)*k, f.From.Lng + (f.To.Lng-f.From.Lng)*k}
	}
	return contract.Telemetry{
		DeliveryID: f.DeliveryID, DroneID: f.DroneID, Seq: seq, Lat: pos.Lat, Lng: pos.Lng,
		OccurredAt: f.TookOffAt.Add(time.Duration(seq) * time.Second),
	}
}

type Fleet struct {
	mu      sync.Mutex
	flights []Flight
	sent    map[int64]int   // última muestra enviada de cada entrega
	cut     map[string]bool // drones sin señal
	back    map[string]bool // recién recuperaron la señal: hay que repetir
}

func NewFleet() *Fleet {
	return &Fleet{sent: map[int64]int{}, cut: map[string]bool{}, back: map[string]bool{}}
}

// SetFlights reemplaza los vuelos abiertos y olvida los que terminaron.
func (f *Fleet) SetFlights(flights []Flight) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sent := map[int64]int{}
	for _, fl := range flights {
		// shortcut: tras un reinicio no se sabe qué se envió y se manda el vuelo
		// desde la muestra 0. fleet descarta las repetidas.
		last, ok := f.sent[fl.DeliveryID]
		if !ok {
			last = -1
		}
		sent[fl.DeliveryID] = last
	}
	f.flights, f.sent = flights, sent
}

// SetSignal devuelve false si el dron no existe.
func (f *Fleet) SetSignal(id string, connected bool) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, known := range ids {
		if known == id {
			if connected && f.cut[id] {
				f.back[id] = true
			}
			f.cut[id] = !connected
			return true
		}
	}
	return false
}

type Status struct {
	ID        string `json:"id"`
	Connected bool   `json:"connected"`
}

func (f *Fleet) Status() []Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []Status{}
	for _, id := range ids {
		out = append(out, Status{id, !f.cut[id]})
	}
	return out
}

// Pending devuelve lo que falta transmitir. Sin señal el dron sigue volando, así
// que lo que falta se acumula y sale todo junto al volver.
func (f *Fleet) Pending(now time.Time) []contract.Telemetry {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []contract.Telemetry
	for _, fl := range f.flights {
		if f.cut[fl.DroneID] {
			continue
		}
		from := f.sent[fl.DeliveryID] + 1
		if f.back[fl.DroneID] {
			from = max(0, from-repeated)
		}
		for seq := from; seq <= min(int(now.Sub(fl.TookOffAt).Seconds()), fl.steps()); seq++ {
			out = append(out, fl.sample(seq))
		}
	}
	return out
}

// Sent anota lo que Kafka aceptó. Si no lo aceptó no se llama, y las mismas
// muestras vuelven a salir en la vuelta siguiente.
func (f *Fleet) Sent(samples []contract.Telemetry) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range samples {
		if last, ok := f.sent[s.DeliveryID]; ok {
			f.sent[s.DeliveryID] = max(last, s.Seq)
		}
		delete(f.back, s.DroneID)
	}
}
