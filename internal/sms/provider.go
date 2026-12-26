package sms

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sync/atomic"
	"time"
)

// Provider simula a la empresa que manda los SMS. Vive en este binario para no
// sumar un servicio, pero se comporta como algo externo: tiene su propia tabla,
// puede estar caído y contesta el acuse por HTTP un rato después.
type Provider struct {
	DB         *sql.DB
	WebhookURL string
	Down       atomic.Bool // en memoria: un reinicio lo "arregla"
}

type Received struct {
	To         string    `json:"to"`
	Body       string    `json:"body"`
	ReceivedAt time.Time `json:"received_at"`
}

// Accept recibe un SMS. Dos pedidos con la misma clave son el mismo SMS: es lo
// único que cubre a quien murió entre enviar y anotar que envió.
func (p *Provider) Accept(ctx context.Context, key, to, body string) error {
	if p.Down.Load() {
		return errors.New("proveedor caído (simulado)")
	}
	if _, err := p.DB.ExecContext(ctx,
		`INSERT INTO sms.provider_received (idempotency_key, phone, body, received_at)
		 VALUES ($1, $2, $3, now()) ON CONFLICT DO NOTHING`, key, to, body); err != nil {
		return err
	}
	if p.WebhookURL != "" {
		time.AfterFunc(500*time.Millisecond, func() { p.acknowledge(key) })
	}
	return nil
}

// shortcut: el acuse se intenta una vez; si se pierde, el SMS queda en "sent".
// Un proveedor real lo reintenta.
func (p *Provider) acknowledge(key string) {
	b, _ := json.Marshal(map[string]string{"idempotency_key": key})
	client := http.Client{Timeout: 3 * time.Second}
	res, err := client.Post(p.WebhookURL, "application/json", bytes.NewReader(b))
	if err != nil {
		log.Printf("proveedor: no pude mandar el acuse de %s: %v", key, err)
		return
	}
	res.Body.Close()
}

// Phone es lo que se ve en la pantalla del cliente, lo más nuevo primero.
func (p *Provider) Phone(ctx context.Context) ([]Received, error) {
	rows, err := p.DB.QueryContext(ctx,
		`SELECT phone, body, received_at FROM sms.provider_received ORDER BY received_at DESC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Received{}
	for rows.Next() {
		var r Received
		if err := rows.Scan(&r.To, &r.Body, &r.ReceivedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
