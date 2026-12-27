// Package sms le avisa al cliente. Un SMS enviado no se puede deshacer: todo lo
// que hay acá existe para no mandar dos veces el mismo, ni uno que ya no sirve.
package sms

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/contract"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/platform"
)

const (
	maxAttempts = 3
	// Un "en camino" más viejo que esto ya no le sirve a nadie.
	staleAfter = 30 * time.Second
	// El primer intento de "en camino" espera un poco: si sms vuelve de una
	// caída, le da tiempo al consumidor a leer que el viaje ya terminó.
	settle = time.Second
)

// backoff: 1 s después del primer intento, 2 s después del segundo.
func backoff(attempt int) time.Duration { return time.Second << (attempt - 1) }

type Store struct {
	DB     *sql.DB
	Outbox *platform.Outbox
}

type Message struct {
	ID         int64     `json:"id"`
	DeliveryID int64     `json:"delivery_id"`
	Kind       string    `json:"kind"`
	To         string    `json:"to"`
	Body       string    `json:"body"`
	Status     string    `json:"status"`
	Attempts   int       `json:"attempts"`
	CreatedAt  time.Time `json:"created_at"`
}

// Key es la clave de idempotencia ante el proveedor. Tiene que ser la misma en
// todos los intentos: una nueva por intento no protegería de nada.
func (m Message) Key() string { return strconv.FormatInt(m.ID, 10) }

// Enqueue anota el aviso que corresponde a un cambio de estado. Solo anota: si
// enviara acá, un cliente con problemas frenaría los avisos de todos.
func (s *Store) Enqueue(ctx context.Context, e contract.StatusChanged, now time.Time) error {
	m := Message{DeliveryID: e.DeliveryID, To: e.CustomerPhone, Status: "queued"}
	next := now
	switch e.Status {
	case contract.Flying:
		m.Kind, m.Body = contract.OnTheWay, fmt.Sprintf("Tu pedido #%d está en camino a %s.", e.DeliveryID, e.Destination)
		next = now.Add(settle)
		if now.Sub(e.OccurredAt) > staleAfter {
			m.Status = "skipped"
		}
	case contract.Delivered:
		m.Kind, m.Body = contract.Result, fmt.Sprintf("Tu pedido #%d fue entregado en %s.", e.DeliveryID, e.Destination)
	case contract.Failed:
		m.Kind, m.Body = contract.Result, fmt.Sprintf("No pudimos entregar tu pedido #%d. Te vamos a contactar.", e.DeliveryID)
	default:
		return nil // al cliente no le contamos los estados internos
	}
	// DO NOTHING cubre dos casos distintos con una sola regla: el mismo evento
	// que Kafka repite, y el segundo "en camino" después de un corte de señal,
	// que es otro evento. Comparar event_id solo cubriría el primero.
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO sms.messages (delivery_id, kind, phone, body, status, next_attempt_at, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (delivery_id, kind) DO NOTHING`,
		m.DeliveryID, m.Kind, m.To, m.Body, m.Status, next, now)
	return err
}

const columns = `id, delivery_id, kind, phone, body, status, attempts, created_at`

func (s *Store) list(ctx context.Context, where string, args ...any) ([]Message, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+columns+` FROM sms.messages `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.DeliveryID, &m.Kind, &m.To, &m.Body, &m.Status, &m.Attempts, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) Recent(ctx context.Context) ([]Message, error) {
	return s.list(ctx, `ORDER BY id DESC LIMIT 50`)
}

// SendDue envía lo que ya le toca. La espera entre intentos vive en la base, así
// que un SMS que espera no frena a los demás ni se olvida en un reinicio.
func (s *Store) SendDue(ctx context.Context, now time.Time, send func(context.Context, Message) error) error {
	// Avisar "en camino" cuando el pedido ya llegó confunde. El límite de 30 s no
	// alcanza: hay viajes que duran menos. Se mira antes de cada intento.
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE sms.messages m SET status = 'skipped'
		 WHERE status = 'queued' AND kind = 'on_the_way' AND next_attempt_at <= $1
		   AND EXISTS (SELECT 1 FROM sms.messages r WHERE r.delivery_id = m.delivery_id AND r.kind = 'result')`, now); err != nil {
		return err
	}
	due, err := s.list(ctx, `WHERE status = 'queued' AND next_attempt_at <= $1 ORDER BY id LIMIT 20`, now)
	if err != nil {
		return err
	}
	for _, m := range due {
		// El intento se anota después de enviar. Si el proceso muere en el medio,
		// se envía de nuevo con la misma clave y el proveedor lo descarta.
		m.Attempts++
		if send(ctx, m) == nil {
			err = s.sent(ctx, m)
		} else {
			err = s.failed(ctx, m, now)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) sent(ctx context.Context, m Message) error {
	// Solo desde queued: el acuse pudo llegar antes y no hay que pisarlo.
	_, err := s.DB.ExecContext(ctx,
		`UPDATE sms.messages SET attempts = $2, status = CASE status WHEN 'queued' THEN 'sent' ELSE status END WHERE id = $1`,
		m.ID, m.Attempts)
	return err
}

func (s *Store) failed(ctx context.Context, m Message, now time.Time) error {
	if m.Attempts < maxAttempts {
		_, err := s.DB.ExecContext(ctx,
			`UPDATE sms.messages SET attempts = $2, next_attempt_at = $3 WHERE id = $1 AND status = 'queued'`,
			m.ID, m.Attempts, now.Add(backoff(m.Attempts)))
		return err
	}
	// Sin más intentos: la entrega ya ocurrió y no hay nada que deshacer. Lo que
	// se puede hacer es avisarle a una persona, y eso lo resuelve el canal.
	return platform.Tx(ctx, s.DB, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`UPDATE sms.messages SET attempts = $2, status = 'failed' WHERE id = $1 AND status = 'queued'`, m.ID, m.Attempts)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		return s.Outbox.Add(ctx, tx, contract.TopicSMSFailed, contract.Key(m.DeliveryID), contract.SMSFailed{
			EventID: contract.NewEventID(), DeliveryID: m.DeliveryID, Kind: m.Kind, OccurredAt: now,
		})
	})
}

// Acknowledge anota el acuse del proveedor. Acepta queued porque el acuse puede
// ganarle a la escritura de "sent".
func (s *Store) Acknowledge(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx,
		`UPDATE sms.messages SET status = 'delivered' WHERE id = $1 AND status IN ('queued', 'sent')`, id)
	return err
}
