// Package contract es lo único que comparten los módulos: la forma de los
// eventos. Ni tablas ni funciones de negocio.
//
// ¿Por qué tan poco? Todo lo que se comparte hay que cambiarlo a la vez. Un
// evento es una promesa hacia afuera; una tabla es un detalle interno que cada
// módulo tiene que poder tocar sin pedir permiso.
//
// Regla para quien consume: ignorar los campos y los estados que no conoce. Así
// la flota puede sumar uno nuevo sin que se rompan los demás.
package contract

import (
	"crypto/rand"
	"strconv"
	"time"
)

const (
	TopicTelemetry     = "telemetry.events"
	TopicStatusChanged = "delivery.status_changed"
	TopicSMSFailed     = "sms.failed"
)

// Estados de una entrega.
const (
	Queued     = "queued"
	Assigned   = "assigned"
	Flying     = "flying"
	SignalLost = "signal_lost"
	Delivered  = "delivered"
	Failed     = "failed"
)

// Avisos posibles al cliente.
const (
	OnTheWay = "on_the_way"
	Result   = "result"
)

// Telemetry es una muestra de un vuelo. Seq son los segundos enteros desde el
// despegue: permite reconocer una muestra repetida sin comparar relojes.
type Telemetry struct {
	DeliveryID int64     `json:"delivery_id"`
	DroneID    string    `json:"drone_id"`
	Seq        int       `json:"seq"`
	Lat        float64   `json:"lat"`
	Lng        float64   `json:"lng"`
	OccurredAt time.Time `json:"occurred_at"`
}

// StatusChanged lleva el teléfono para que sms no tenga que preguntárselo a
// fleet. El costo es un dato personal en el log de Kafka; acá son inventados.
type StatusChanged struct {
	EventID       string `json:"event_id"`
	DeliveryID    int64  `json:"delivery_id"`
	Version       int    `json:"version"`
	Status        string `json:"status"`
	DroneID       string `json:"drone_id"`
	Destination   string `json:"destination"`
	CustomerPhone string `json:"customer_phone"`
	// Cuándo pasó, no cuándo nos enteramos: con telemetría atrasada difieren.
	OccurredAt time.Time `json:"occurred_at"`
}

type SMSFailed struct {
	EventID    string    `json:"event_id"`
	DeliveryID int64     `json:"delivery_id"`
	Kind       string    `json:"kind"`
	OccurredAt time.Time `json:"occurred_at"`
}

func NewEventID() string { return rand.Text() }

// Key es la clave de Kafka: los eventos de una entrega caen en la misma
// partición y se leen en el orden en que se publicaron.
func Key(deliveryID int64) string { return strconv.FormatInt(deliveryID, 10) }
