package fleet

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/contract"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/platform"
)

// startupLimit: si después de arrancar no llega ninguna muestra, a los 40 s se
// empieza a controlar igual. Kafka tarda hasta 30 s en dar por muerto a un
// consumidor que no se despidió y pasarle la partición al nuevo.
const startupLimit = 40 * time.Second

// Watch decide desde cuándo se puede culpar a un dron por su silencio. Recién
// arrancado, el que no escuchaba era fleet.
type Watch struct {
	started time.Time
	first   atomic.Pointer[time.Time] // cuándo se leyó la primera muestra
}

func (w *Watch) Heard(now time.Time) { w.first.CompareAndSwap(nil, &now) }

func (w *Watch) Ready(now time.Time) bool {
	if f := w.first.Load(); f != nil && now.Sub(*f) >= SignalTimeout {
		return true
	}
	return now.Sub(w.started) >= startupLimit
}

func Run(ctx context.Context, dsn, broker string) {
	db := platform.OpenDB(dsn)
	defer db.Close()
	writer := platform.NewWriter(broker)
	defer writer.Close()
	s := &Store{DB: db, Outbox: &platform.Outbox{DB: db, Table: "fleet.outbox", Writer: writer}}
	watch := &Watch{started: time.Now()}

	// Antes de salir se espera a todos: el consumidor tiene que despedirse de Kafka.
	var tasks sync.WaitGroup
	defer tasks.Wait()

	tasks.Go(func() { s.Outbox.Run(ctx) })
	tasks.Go(func() {
		platform.Every(ctx, 2*time.Second, "asignación", func(ctx context.Context) error {
			return s.Assign(ctx, time.Now())
		})
	})
	tasks.Go(func() {
		platform.Every(ctx, time.Second, "control de señal", func(ctx context.Context) error {
			if !watch.Ready(time.Now()) {
				return nil
			}
			return s.LoseSignal(ctx, time.Now())
		})
	})
	tasks.Go(func() {
		platform.Consume(ctx, broker, "fleet", contract.TopicTelemetry, func(ctx context.Context, t contract.Telemetry) error {
			watch.Heard(time.Now())
			return s.Sample(ctx, t, time.Now())
		})
	})
	platform.Serve(ctx, routes(s))
}

var phone = regexp.MustCompile(`^\+?[0-9]{8,15}$`)

// Flight es lo que un dron necesita saber para volar.
type Flight struct {
	DeliveryID int64     `json:"delivery_id"`
	DroneID    string    `json:"drone_id"`
	From       Point     `json:"from"`
	To         Point     `json:"to"`
	TookOffAt  time.Time `json:"took_off_at"`
}

func routes(s *Store) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/deliveries", func(w http.ResponseWriter, r *http.Request) {
		ds, err := s.Recent(r.Context())
		if err != nil {
			platform.Internal(w, err)
			return
		}
		platform.JSON(w, http.StatusOK, ds)
	})
	mux.HandleFunc("POST /api/deliveries", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Destination   string `json:"destination"`
			CustomerPhone string `json:"customer_phone"`
		}
		if !platform.Decode(w, r, &in) {
			return
		}
		if _, ok := Destinations[in.Destination]; !ok {
			platform.Error(w, http.StatusBadRequest, "destino desconocido")
			return
		}
		if !phone.MatchString(in.CustomerPhone) {
			platform.Error(w, http.StatusBadRequest, "el teléfono lleva de 8 a 15 dígitos, con + opcional")
			return
		}
		d, err := s.Create(r.Context(), in.Destination, in.CustomerPhone, time.Now())
		if err != nil {
			platform.Internal(w, err)
			return
		}
		platform.JSON(w, http.StatusCreated, d)
	})
	mux.HandleFunc("POST /api/deliveries/{id}/dispatch", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			platform.Error(w, http.StatusNotFound, ErrNotFound.Error())
			return
		}
		d, err := s.Dispatch(r.Context(), id, time.Now())
		switch {
		case errors.Is(err, ErrNotFound):
			platform.Error(w, http.StatusNotFound, err.Error())
		case errors.Is(err, ErrNotAssigned):
			platform.Error(w, http.StatusConflict, err.Error())
		case err != nil:
			platform.Internal(w, err)
		default:
			platform.JSON(w, http.StatusOK, d)
		}
	})
	// Solo para drones: nginx no reenvía /internal.
	mux.HandleFunc("GET /internal/flights", func(w http.ResponseWriter, r *http.Request) {
		ds, err := s.Open(r.Context())
		if err != nil {
			platform.Internal(w, err)
			return
		}
		out := []Flight{}
		for _, d := range ds {
			out = append(out, Flight{d.ID, *d.DroneID, Hub, Destinations[d.Destination], *d.TookOffAt})
		}
		platform.JSON(w, http.StatusOK, out)
	})
	return mux
}
