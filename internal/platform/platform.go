// Package platform tiene la plomería que no sabe nada de drones, chats ni SMS:
// abrir la base, servir HTTP, y publicar y consumir Kafka.
package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/lib/pq"
)

// Context se cancela con la señal que manda `docker compose stop`. Cerrar
// prolijo importa: el consumidor avisa que se va y Kafka no tiene que esperar
// a darlo por muerto.
func Context() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func Env(name string) string {
	v := os.Getenv(name)
	if v == "" {
		log.Fatalf("falta la variable %s", name)
	}
	return v
}

func OpenDB(dsn string) *sql.DB {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		log.Fatal(err)
	}
	db.SetMaxOpenConns(10)
	return db
}

// Tx corre fn en una transacción: o queda todo, o no queda nada.
func Tx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Every repite fn hasta que se cancele el contexto. Un error se anota y se
// vuelve a intentar en la vuelta siguiente: el trabajo pendiente está guardado.
func Every(ctx context.Context, d time.Duration, name string, fn func(context.Context) error) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := fn(ctx); err != nil && ctx.Err() == nil {
				log.Printf("%s: %v", name, err)
			}
		}
	}
}

// Serve atiende HTTP en :8080 hasta que se cancele el contexto.
func Serve(ctx context.Context, mux *http.ServeMux) {
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	srv := &http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-stopped
}

func JSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("http: %v", err)
	}
}

func Error(w http.ResponseWriter, code int, msg string) {
	JSON(w, code, map[string]string{"error": msg})
}

// Internal anota el detalle y le muestra al navegador solo que algo falló.
func Internal(w http.ResponseWriter, err error) {
	log.Printf("http: %v", err)
	Error(w, http.StatusInternalServerError, "error interno")
}

// Decode lee un body JSON chico. Si no se puede, contesta 400 y devuelve false.
func Decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(v); err != nil {
		Error(w, http.StatusBadRequest, "el body no es un JSON válido")
		return false
	}
	return true
}
