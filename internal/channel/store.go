// Package channel es el canal #operaciones: mensajes de personas y avisos
// automáticos de las entregas, en vivo.
package channel

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/contract"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/platform"
)

// bot firma los avisos automáticos.
const bot = "central"

type Store struct{ DB *sql.DB }

type Message struct {
	ID         int64      `json:"id"`
	User       string     `json:"user"`
	Text       string     `json:"text"`
	DeliveryID *int64     `json:"delivery_id"`
	Kind       *string    `json:"kind"`
	OccurredAt time.Time  `json:"occurred_at"`
	ResolvedAt *time.Time `json:"resolved_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

const columns = `id, author, text, delivery_id, kind, occurred_at, resolved_at, created_at`

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func query(ctx context.Context, q querier, sql string, args ...any) ([]Message, error) {
	rows, err := q.QueryContext(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.User, &m.Text, &m.DeliveryID, &m.Kind, &m.OccurredAt, &m.ResolvedAt, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Recent devuelve los últimos 100, del más viejo al más nuevo.
func (s *Store) Recent(ctx context.Context) ([]Message, error) {
	return query(ctx, s.DB, `SELECT * FROM (SELECT `+columns+` FROM channel.messages ORDER BY id DESC LIMIT 100) m ORDER BY id`)
}

func (s *Store) Say(ctx context.Context, user, text string, now time.Time) ([]Message, error) {
	return query(ctx, s.DB,
		`INSERT INTO channel.messages (author, text, occurred_at, created_at) VALUES ($1, $2, $3, $3) RETURNING `+columns,
		user, text, now)
}

func text(e contract.StatusChanged) string {
	switch e.Status {
	case contract.Queued:
		return fmt.Sprintf("Entrega #%d a %s: esperando un dron.", e.DeliveryID, e.Destination)
	case contract.Assigned:
		return fmt.Sprintf("Entrega #%d: asignada a %s, lista para despachar.", e.DeliveryID, e.DroneID)
	case contract.Flying:
		return fmt.Sprintf("Entrega #%d: %s despegó hacia %s.", e.DeliveryID, e.DroneID, e.Destination)
	case contract.SignalLost:
		return fmt.Sprintf("Entrega #%d: se perdió la señal de %s.", e.DeliveryID, e.DroneID)
	case contract.Delivered:
		return fmt.Sprintf("Entrega #%d: entregada en %s.", e.DeliveryID, e.Destination)
	case contract.Failed:
		return fmt.Sprintf("Entrega #%d: %s salió de la zona permitida. No se entregó.", e.DeliveryID, e.DroneID)
	}
	return ""
}

// StatusChanged procesa un cambio de estado y devuelve los mensajes nuevos o
// modificados, para mandarlos por WebSocket después del COMMIT.
func (s *Store) StatusChanged(ctx context.Context, e contract.StatusChanged, now time.Time) (changed []Message, err error) {
	err = platform.Tx(ctx, s.DB, func(tx *sql.Tx) error {
		// Si la versión ya se conocía, el evento es repetido y no toca ninguna fila.
		res, err := tx.ExecContext(ctx,
			`INSERT INTO channel.deliveries AS d (delivery_id, last_version) VALUES ($1, $2)
			 ON CONFLICT (delivery_id) DO UPDATE SET last_version = EXCLUDED.last_version
			 WHERE d.last_version < EXCLUDED.last_version`, e.DeliveryID, e.Version)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		body := text(e)
		if body == "" {
			return nil // un estado que todavía no conocemos
		}
		// Los tres cierran la alerta: un corte largo termina en delivered o failed
		// sin volver a pasar por flying.
		if e.Status == contract.Flying || e.Status == contract.Delivered || e.Status == contract.Failed {
			if changed, err = query(ctx, tx,
				`UPDATE channel.messages SET resolved_at = $2
				 WHERE delivery_id = $1 AND kind = 'signal_lost' AND resolved_at IS NULL RETURNING `+columns, e.DeliveryID, now); err != nil {
				return err
			}
		}
		// Volver a flying no es una noticia nueva, ya está dicho que despegó. Otro
		// corte sí importa, pero reabre la misma alerta en vez de sumar otra.
		onConflict := `DO NOTHING`
		if e.Status == contract.SignalLost {
			onConflict = `DO UPDATE SET occurred_at = EXCLUDED.occurred_at, created_at = EXCLUDED.created_at, resolved_at = NULL`
		}
		added, err := query(ctx, tx,
			`INSERT INTO channel.messages (author, text, delivery_id, kind, occurred_at, created_at) VALUES ($1, $2, $3, $4, $5, $6)
			 ON CONFLICT (delivery_id, kind) `+onConflict+` RETURNING `+columns,
			bot, body, e.DeliveryID, e.Status, e.OccurredAt, now)
		changed = append(changed, added...)
		return err
	})
	if err != nil {
		return nil, err
	}
	return changed, nil
}

// SMSFailed le pasa el problema a una persona. Es la compensación: ni el vuelo
// ni el SMS se pueden deshacer.
func (s *Store) SMSFailed(ctx context.Context, e contract.SMSFailed, now time.Time) ([]Message, error) {
	what := "el resultado"
	if e.Kind == contract.OnTheWay {
		what = "que el pedido está en camino"
	}
	return query(ctx, s.DB,
		`INSERT INTO channel.messages (author, text, delivery_id, kind, occurred_at, created_at) VALUES ($1, $2, $3, $4, $5, $6)
		 ON CONFLICT (delivery_id, kind) DO NOTHING RETURNING `+columns,
		bot, fmt.Sprintf("Entrega #%d: no salió el SMS que avisa %s. Hay que llamar al cliente.", e.DeliveryID, what),
		e.DeliveryID, "sms_failed_"+e.Kind, e.OccurredAt, now)
}
