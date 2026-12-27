package platform

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/segmentio/kafka-go"
)

func NewWriter(broker string) *kafka.Writer {
	return &kafka.Writer{
		Addr:         kafka.TCP(broker),
		Balancer:     &kafka.Hash{},
		RequiredAcks: kafka.RequireAll,
		BatchTimeout: 10 * time.Millisecond,
		WriteTimeout: 5 * time.Second,
	}
}

// Consume lee un topic con su propio grupo y le pasa cada evento a handle.
//
// El orden es: guardar y recién después confirmar el offset. Si el proceso muere
// en el medio, el evento vuelve a llegar (al menos una vez) y handle tiene que
// tolerarlo. Al revés, el evento se perdería sin que nadie se entere.
//
// Si handle falla se insiste con el MISMO evento: saltearlo rompería el orden.
func Consume[T any](ctx context.Context, broker, group, topic string, handle func(context.Context, T) error) {
	r := kafka.NewReader(kafka.ReaderConfig{
		Brokers: []string{broker}, GroupID: group, Topic: topic,
		StartOffset: kafka.FirstOffset, MaxWait: 500 * time.Millisecond,
	})
	defer r.Close()
	for ctx.Err() == nil {
		m, err := r.FetchMessage(ctx)
		if err != nil {
			if !wait(ctx) {
				return
			}
			log.Printf("kafka: no pude leer %s: %v", topic, err)
			continue
		}
		var v T
		if err := json.Unmarshal(m.Value, &v); err != nil {
			// shortcut: un evento ilegible se anota y se saltea; con productores
			// ajenos haría falta apartarlo en un Dead Letter Topic.
			log.Printf("kafka: %s offset %d ilegible, lo salteo: %v", topic, m.Offset, err)
		} else {
			for err := handle(ctx, v); err != nil; err = handle(ctx, v) {
				if !wait(ctx) {
					return
				}
				log.Printf("kafka: %s offset %d, reintento: %v", topic, m.Offset, err)
			}
		}
		if err := r.CommitMessages(ctx, m); err != nil && ctx.Err() == nil {
			log.Printf("kafka: no pude confirmar %s offset %d: %v", topic, m.Offset, err)
		}
	}
}

// wait espera un segundo; devuelve false si hay que terminar.
func wait(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(time.Second):
		return true
	}
}
