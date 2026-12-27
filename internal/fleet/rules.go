// Package fleet decide el estado de cada entrega. Es el único que lo decide: los
// drones solo cuentan dónde están y los demás módulos se enteran por eventos.
package fleet

import (
	"math"
	"time"

	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/contract"
)

// SignalTimeout: tanto silencio es un corte, y una muestra con menos antigüedad
// que esto prueba que la señal volvió.
const SignalTimeout = 5 * time.Second

type Point struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// Hub Centro: de acá salen todos los drones.
var Hub = Point{-34.6037, -58.3816}

// Destinations es una lista fija: no hay mapa. Quilmes queda fuera de la zona a
// propósito, para poder ver una entrega que falla.
var Destinations = map[string]Point{
	"Recoleta":      {-34.5875, -58.3930}, // ~2 km, viaje corto
	"Caballito":     {-34.6190, -58.4410}, // ~6 km
	"Villa Urquiza": {-34.5730, -58.4870}, // ~10 km, da tiempo a cortar la señal
	"Quilmes":       {-34.7206, -58.2546}, // fuera de CABA
}

// inZone: rectángulo aproximado de CABA.
func inZone(p Point) bool {
	return p.Lat >= -34.705 && p.Lat <= -34.527 && p.Lng >= -58.531 && p.Lng <= -58.335
}

// distance en metros. A escala de ciudad alcanza con tomar la Tierra como plana.
func distance(a, b Point) float64 {
	const perDegree = 111_195
	dy := (b.Lat - a.Lat) * perDegree
	dx := (b.Lng - a.Lng) * perDegree * math.Cos(a.Lat*math.Pi/180)
	return math.Hypot(dx, dy)
}

type Delivery struct {
	ID            int64      `json:"id"`
	Destination   string     `json:"destination"`
	CustomerPhone string     `json:"customer_phone"`
	Status        string     `json:"status"`
	Version       int        `json:"version"`
	DroneID       *string    `json:"drone_id"`
	TookOffAt     *time.Time `json:"took_off_at"`
	LastSeq       int        `json:"-"`
	LastLat       *float64   `json:"lat"`
	LastLng       *float64   `json:"lng"`
	LastSeenAt    *time.Time `json:"last_seen_at"`
	CreatedAt     time.Time  `json:"created_at"`
	Progress      float64    `json:"progress"` // 0 a 1, calculado al leer
}

func (d *Delivery) progress() float64 {
	if d.LastLat == nil {
		return 0
	}
	to := Destinations[d.Destination]
	return max(0, 1-distance(Point{*d.LastLat, *d.LastLng}, to)/distance(Hub, to))
}

// Apply incorpora una muestra que llegó en `now`. Devuelve si la muestra era
// nueva; si además cambió el estado, d.Status es distinto del que tenía.
//
// Las muestras llegan repetidas y atrasadas. Descartar por seq resuelve las
// repetidas; las atrasadas sirven (cuentan dónde estuvo el dron, incluso si
// llegó), pero no prueban que haya señal AHORA.
func (d *Delivery) Apply(s contract.Telemetry, now time.Time) bool {
	if d.Status != contract.Flying && d.Status != contract.SignalLost {
		return false // los estados finales no se mueven
	}
	if s.Seq <= d.LastSeq {
		return false
	}
	d.LastSeq, d.LastLat, d.LastLng, d.LastSeenAt = s.Seq, &s.Lat, &s.Lng, &now

	pos := Point{s.Lat, s.Lng}
	switch {
	case !inZone(pos):
		d.Status = contract.Failed
	case distance(pos, Destinations[d.Destination]) < 1:
		d.Status = contract.Delivered
	case now.Sub(s.OccurredAt) < SignalTimeout:
		d.Status = contract.Flying
	}
	return true
}
