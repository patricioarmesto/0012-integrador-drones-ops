package sms

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/contract"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/platform"
)

func Run(ctx context.Context, dsn, broker string) {
	db := platform.OpenDB(dsn)
	defer db.Close()
	writer := platform.NewWriter(broker)
	defer writer.Close()
	s := &Store{DB: db, Outbox: &platform.Outbox{DB: db, Table: "sms.outbox", Writer: writer}}
	p := &Provider{DB: db, WebhookURL: "http://127.0.0.1:8080/webhooks/sms"}

	// Antes de salir se espera a todos: el consumidor tiene que despedirse de Kafka.
	var tasks sync.WaitGroup
	defer tasks.Wait()

	tasks.Go(func() { s.Outbox.Run(ctx) })
	tasks.Go(func() {
		platform.Consume(ctx, broker, "sms", contract.TopicStatusChanged, func(ctx context.Context, e contract.StatusChanged) error {
			return s.Enqueue(ctx, e, time.Now())
		})
	})
	tasks.Go(func() {
		platform.Every(ctx, 200*time.Millisecond, "envío", func(ctx context.Context) error {
			return s.SendDue(ctx, time.Now(), func(ctx context.Context, m Message) error {
				return p.Accept(ctx, m.Key(), m.To, m.Body)
			})
		})
	})
	platform.Serve(ctx, routes(s, p))
}

func routes(s *Store, p *Provider) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/sms", func(w http.ResponseWriter, r *http.Request) {
		ms, err := s.Recent(r.Context())
		if err != nil {
			platform.Internal(w, err)
			return
		}
		platform.JSON(w, http.StatusOK, ms)
	})
	mux.HandleFunc("GET /api/sms/phone", func(w http.ResponseWriter, r *http.Request) {
		ms, err := p.Phone(r.Context())
		if err != nil {
			platform.Internal(w, err)
			return
		}
		platform.JSON(w, http.StatusOK, map[string]any{"provider_down": p.Down.Load(), "messages": ms})
	})
	mux.HandleFunc("POST /api/sms/provider", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Down *bool `json:"down"`
		}
		if !platform.Decode(w, r, &in) {
			return
		}
		if in.Down == nil {
			platform.Error(w, http.StatusBadRequest, "falta down")
			return
		}
		p.Down.Store(*in.Down)
		platform.JSON(w, http.StatusOK, map[string]bool{"down": *in.Down})
	})
	// Solo para el proveedor: nginx no reenvía /webhooks.
	mux.HandleFunc("POST /webhooks/sms", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Key string `json:"idempotency_key"`
		}
		if !platform.Decode(w, r, &in) {
			return
		}
		id, err := strconv.ParseInt(in.Key, 10, 64)
		if err != nil {
			platform.Error(w, http.StatusBadRequest, "idempotency_key inválida")
			return
		}
		if err := s.Acknowledge(r.Context(), id); err != nil {
			platform.Internal(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}
