package drones

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/segmentio/kafka-go"

	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/contract"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/platform"
)

func Run(ctx context.Context, fleetURL, broker string) {
	writer := platform.NewWriter(broker)
	defer writer.Close()
	f := NewFleet()

	// Antes de salir se espera a todos: el consumidor tiene que despedirse de Kafka.
	var tasks sync.WaitGroup
	defer tasks.Wait()

	// Van por separado: si fleet no contesta, se sigue volando con la última
	// lista. Los drones no aterrizan porque se cayó la oficina.
	tasks.Go(func() {
		platform.Every(ctx, time.Second, "vuelos", func(ctx context.Context) error {
			flights, err := fetch(ctx, fleetURL)
			if err != nil {
				return err
			}
			f.SetFlights(flights)
			return nil
		})
	})
	tasks.Go(func() {
		platform.Every(ctx, time.Second, "telemetría", func(ctx context.Context) error {
			samples := f.Pending(time.Now())
			if len(samples) == 0 {
				return nil
			}
			msgs := make([]kafka.Message, len(samples))
			for i, s := range samples {
				b, err := json.Marshal(s)
				if err != nil {
					return err
				}
				msgs[i] = kafka.Message{Topic: contract.TopicTelemetry, Key: []byte(contract.Key(s.DeliveryID)), Value: b}
			}
			if err := writer.WriteMessages(ctx, msgs...); err != nil {
				return err
			}
			f.Sent(samples)
			return nil
		})
	})

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/drones", func(w http.ResponseWriter, _ *http.Request) {
		platform.JSON(w, http.StatusOK, f.Status())
	})
	mux.HandleFunc("POST /api/drones/{id}/signal", func(w http.ResponseWriter, r *http.Request) {
		// Puntero para distinguir "false" de "no vino".
		var in struct {
			Connected *bool `json:"connected"`
		}
		if !platform.Decode(w, r, &in) {
			return
		}
		if in.Connected == nil {
			platform.Error(w, http.StatusBadRequest, "falta connected")
			return
		}
		if !f.SetSignal(r.PathValue("id"), *in.Connected) {
			platform.Error(w, http.StatusNotFound, "el dron no existe")
			return
		}
		platform.JSON(w, http.StatusOK, Status{r.PathValue("id"), *in.Connected})
	})
	platform.Serve(ctx, mux)
}

func fetch(ctx context.Context, fleetURL string) ([]Flight, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fleetURL+"/internal/flights", nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fleet contestó %s", res.Status)
	}
	var out []Flight
	return out, json.NewDecoder(res.Body).Decode(&out)
}
