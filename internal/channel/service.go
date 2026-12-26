package channel

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/contract"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/platform"
)

const (
	maxUser = 30
	maxText = 500
)

func clean(s string, limit int) (string, bool) {
	s = strings.TrimSpace(s)
	return s, s != "" && utf8.RuneCountInString(s) <= limit
}

func Run(ctx context.Context, dsn, broker string) {
	db := platform.OpenDB(dsn)
	defer db.Close()
	s, hub := &Store{DB: db}, NewHub()

	// Antes de salir se espera a todos: el consumidor tiene que despedirse de Kafka.
	var tasks sync.WaitGroup
	defer tasks.Wait()

	// Primero la base y después el WebSocket. Si muere en el medio, el aviso está
	// en el historial que cada navegador pide al reconectar.
	tasks.Go(func() {
		platform.Consume(ctx, broker, "channel", contract.TopicStatusChanged, func(ctx context.Context, e contract.StatusChanged) error {
			ms, err := s.StatusChanged(ctx, e, time.Now())
			hub.Broadcast(ms)
			return err
		})
	})
	tasks.Go(func() {
		platform.Consume(ctx, broker, "channel-sms", contract.TopicSMSFailed, func(ctx context.Context, e contract.SMSFailed) error {
			ms, err := s.SMSFailed(ctx, e, time.Now())
			hub.Broadcast(ms)
			return err
		})
	})
	platform.Serve(ctx, routes(s, hub))
}

func routes(s *Store, hub *Hub) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws", hub.ServeWS)
	mux.HandleFunc("GET /api/messages", func(w http.ResponseWriter, r *http.Request) {
		ms, err := s.Recent(r.Context())
		if err != nil {
			platform.Internal(w, err)
			return
		}
		platform.JSON(w, http.StatusOK, ms)
	})
	mux.HandleFunc("POST /api/messages", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ User, Text string }
		if !platform.Decode(w, r, &in) {
			return
		}
		user, okUser := clean(in.User, maxUser)
		text, okText := clean(in.Text, maxText)
		// Nadie puede hacerse pasar por los avisos automáticos.
		if !okUser || !okText || strings.EqualFold(user, bot) {
			platform.Error(w, http.StatusBadRequest, "hacen falta user (hasta 30, distinto de central) y text (hasta 500)")
			return
		}
		ms, err := s.Say(r.Context(), user, text, time.Now())
		if err != nil {
			platform.Internal(w, err)
			return
		}
		hub.Broadcast(ms)
		platform.JSON(w, http.StatusCreated, ms[0])
	})
	return mux
}
