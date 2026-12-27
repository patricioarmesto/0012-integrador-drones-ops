package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/segmentio/kafka-go"
)

// Outbox publica los eventos que un módulo guardó en su propia tabla.
//
// ¿Por qué no publicar directo después del COMMIT? Porque son dos sistemas: si
// el proceso muere entre uno y otro, la entrega cambió y nadie se entera. Con el
// evento en la misma transacción, o quedan los dos o no queda ninguno.
//
// Si muere entre publicar y marcar, el evento sale dos veces. Eso es a
// propósito: repetir se puede detectar del otro lado, perder no.
type Outbox struct {
	DB     *sql.DB
	Table  string // siempre una constante del módulo, nunca un dato de afuera
	Writer interface {
		WriteMessages(context.Context, ...kafka.Message) error
	}
}

// Add se llama dentro de la transacción que hace el cambio.
func (o *Outbox) Add(ctx context.Context, tx *sql.Tx, topic, key string, event any) error {
	b, err := json.Marshal(event)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO `+o.Table+` (topic, key, payload) VALUES ($1, $2, $3)`, topic, key, string(b))
	return err
}

func (o *Outbox) Run(ctx context.Context) {
	Every(ctx, 200*time.Millisecond, "outbox", o.Flush)
}

// Flush publica los pendientes en orden. Si uno falla corta ahí: seguir con los
// de atrás los haría llegar antes.
func (o *Outbox) Flush(ctx context.Context) error {
	type event struct {
		id         int64
		topic, key string
		payload    []byte
	}
	rows, err := o.DB.QueryContext(ctx,
		`SELECT id, topic, key, payload FROM `+o.Table+` WHERE published_at IS NULL ORDER BY id LIMIT 100`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var pending []event
	for rows.Next() {
		var e event
		if err := rows.Scan(&e.id, &e.topic, &e.key, &e.payload); err != nil {
			return err
		}
		pending = append(pending, e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, e := range pending {
		if err := o.Writer.WriteMessages(ctx, kafka.Message{Topic: e.topic, Key: []byte(e.key), Value: e.payload}); err != nil {
			return err
		}
		if _, err := o.DB.ExecContext(ctx, `UPDATE `+o.Table+` SET published_at = now() WHERE id = $1`, e.id); err != nil {
			return err
		}
	}
	return nil
}
