package fleet

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/contract"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/platform"
)

var (
	ErrNotFound    = errors.New("la entrega no existe")
	ErrNotAssigned = errors.New("la entrega no está lista para despachar")
)

type Store struct {
	DB     *sql.DB
	Outbox *platform.Outbox
}

const columns = `id, destination, customer_phone, status, version, drone_id, took_off_at,
	last_seq, last_lat, last_lng, last_seen_at, created_at`

func scan(row interface{ Scan(...any) error }) (Delivery, error) {
	var d Delivery
	err := row.Scan(&d.ID, &d.Destination, &d.CustomerPhone, &d.Status, &d.Version, &d.DroneID, &d.TookOffAt,
		&d.LastSeq, &d.LastLat, &d.LastLng, &d.LastSeenAt, &d.CreatedAt)
	return d, err
}

// lock lee una entrega y la bloquea hasta el final de la transacción: el botón,
// la telemetría y el control de señal pueden tocarla a la vez.
func lock(ctx context.Context, tx *sql.Tx, id int64) (Delivery, error) {
	return scan(tx.QueryRowContext(ctx, `SELECT `+columns+` FROM fleet.deliveries WHERE id = $1 FOR UPDATE`, id))
}

func query(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, sql string, args ...any) ([]Delivery, error) {
	rows, err := q.QueryContext(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Delivery{}
	for rows.Next() {
		d, err := scan(rows)
		if err != nil {
			return nil, err
		}
		d.Progress = d.progress()
		out = append(out, d)
	}
	return out, rows.Err()
}

// changed guarda un cambio de estado y su evento juntos. Todo cambio pasa por
// acá: es lo que garantiza que ninguno quede sin anunciar.
func (s *Store) changed(ctx context.Context, tx *sql.Tx, d *Delivery, occurredAt time.Time) error {
	d.Version++
	if err := update(ctx, tx, *d); err != nil {
		return err
	}
	if d.Status == contract.Delivered || d.Status == contract.Failed {
		// Sin vuelo de regreso: se considera que el dron ya volvió al hub.
		if _, err := tx.ExecContext(ctx, `UPDATE fleet.drones SET status = 'free' WHERE id = $1`, d.DroneID); err != nil {
			return err
		}
	}
	return s.announce(ctx, tx, *d, occurredAt)
}

func update(ctx context.Context, tx *sql.Tx, d Delivery) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE fleet.deliveries SET status = $2, version = $3, drone_id = $4, took_off_at = $5,
			last_seq = $6, last_lat = $7, last_lng = $8, last_seen_at = $9 WHERE id = $1`,
		d.ID, d.Status, d.Version, d.DroneID, d.TookOffAt, d.LastSeq, d.LastLat, d.LastLng, d.LastSeenAt)
	return err
}

func (s *Store) announce(ctx context.Context, tx *sql.Tx, d Delivery, occurredAt time.Time) error {
	e := contract.StatusChanged{
		EventID: contract.NewEventID(), DeliveryID: d.ID, Version: d.Version, Status: d.Status,
		Destination: d.Destination, CustomerPhone: d.CustomerPhone, OccurredAt: occurredAt,
	}
	if d.DroneID != nil {
		e.DroneID = *d.DroneID
	}
	return s.Outbox.Add(ctx, tx, contract.TopicStatusChanged, contract.Key(d.ID), e)
}

func (s *Store) Create(ctx context.Context, destination, phone string, now time.Time) (d Delivery, err error) {
	err = platform.Tx(ctx, s.DB, func(tx *sql.Tx) error {
		d, err = scan(tx.QueryRowContext(ctx,
			`INSERT INTO fleet.deliveries (destination, customer_phone, status, version, created_at)
			 VALUES ($1, $2, 'queued', 1, $3) RETURNING `+columns, destination, phone, now))
		if err != nil {
			return err
		}
		return s.announce(ctx, tx, d, now)
	})
	return d, err
}

func (s *Store) Recent(ctx context.Context) ([]Delivery, error) {
	return query(ctx, s.DB, `SELECT `+columns+` FROM fleet.deliveries ORDER BY id DESC LIMIT 50`)
}

// Open lista los vuelos sin terminar: es lo que drones necesita para volar.
func (s *Store) Open(ctx context.Context) ([]Delivery, error) {
	return query(ctx, s.DB, `SELECT `+columns+` FROM fleet.deliveries WHERE status IN ('flying', 'signal_lost') ORDER BY id`)
}

// Assign le da un dron libre a cada entrega en espera, de la más vieja a la más
// nueva, hasta que se acaben los drones.
func (s *Store) Assign(ctx context.Context, now time.Time) error {
	for {
		err := platform.Tx(ctx, s.DB, func(tx *sql.Tx) error {
			d, err := scan(tx.QueryRowContext(ctx,
				`SELECT `+columns+` FROM fleet.deliveries WHERE status = 'queued' ORDER BY id LIMIT 1 FOR UPDATE`))
			if err != nil {
				return err
			}
			if err := tx.QueryRowContext(ctx,
				`UPDATE fleet.drones SET status = 'busy'
				 WHERE id = (SELECT id FROM fleet.drones WHERE status = 'free' ORDER BY id LIMIT 1 FOR UPDATE)
				 RETURNING id`).Scan(&d.DroneID); err != nil {
				return err
			}
			d.Status = contract.Assigned
			return s.changed(ctx, tx, &d, now)
		})
		if errors.Is(err, sql.ErrNoRows) {
			return nil // no quedan entregas o no quedan drones
		}
		if err != nil {
			return err
		}
	}
}

func (s *Store) Dispatch(ctx context.Context, id int64, now time.Time) (d Delivery, err error) {
	err = platform.Tx(ctx, s.DB, func(tx *sql.Tx) error {
		d, err = lock(ctx, tx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if d.Status != contract.Assigned {
			return ErrNotAssigned
		}
		d.Status, d.TookOffAt = contract.Flying, &now
		return s.changed(ctx, tx, &d, now)
	})
	return d, err
}

// Sample procesa una muestra de telemetría.
func (s *Store) Sample(ctx context.Context, t contract.Telemetry, now time.Time) error {
	return platform.Tx(ctx, s.DB, func(tx *sql.Tx) error {
		d, err := lock(ctx, tx, t.DeliveryID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		before := d.Status
		if !d.Apply(t, now) {
			return nil
		}
		if d.Status == before {
			return update(ctx, tx, d)
		}
		// La hora del evento es la de la muestra: si aterrizó sin señal, la
		// entrega fue en ese momento y no ahora.
		return s.changed(ctx, tx, &d, t.OccurredAt)
	})
}

// LoseSignal marca los vuelos que llevan SignalTimeout sin dar noticias. Cuenta
// desde el despegue si nunca llegó una muestra: con last_seen_at en NULL, la
// comparación sola no daría verdadera nunca.
func (s *Store) LoseSignal(ctx context.Context, now time.Time) error {
	return platform.Tx(ctx, s.DB, func(tx *sql.Tx) error {
		silent, err := query(ctx, tx,
			`SELECT `+columns+` FROM fleet.deliveries
			 WHERE status = 'flying' AND COALESCE(last_seen_at, took_off_at) <= $1 ORDER BY id FOR UPDATE`,
			now.Add(-SignalTimeout))
		if err != nil {
			return err
		}
		for _, d := range silent {
			d.Status = contract.SignalLost
			if err := s.changed(ctx, tx, &d, now); err != nil {
				return err
			}
		}
		return nil
	})
}
