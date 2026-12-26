package platform_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/platform"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/testdb"
	"github.com/segmentio/kafka-go"
)

// La anti-meta del diseño: que un módulo lea las tablas de otro.
func TestCadaModuloSoloVeSuEsquema(t *testing.T) {
	tables := map[string]string{"fleet": "fleet.deliveries", "channel": "channel.messages", "sms": "sms.messages"}
	for user := range tables {
		db := testdb.Open(t, user)
		for owner, table := range tables {
			_, err := db.Exec(`SELECT 1 FROM ` + table)
			if owner == user && err != nil {
				t.Errorf("%s no puede leer lo suyo: %v", user, err)
			}
			if owner != user && (err == nil || !strings.Contains(err.Error(), "permission denied")) {
				t.Errorf("%s pudo leer %s (err=%v)", user, table, err)
			}
		}
	}
}

type fakeWriter struct {
	sent   []string
	failOn string
}

func (f *fakeWriter) WriteMessages(_ context.Context, ms ...kafka.Message) error {
	for _, m := range ms {
		if string(m.Key) == f.failOn {
			return errors.New("kafka caído")
		}
		f.sent = append(f.sent, string(m.Key))
	}
	return nil
}

func TestOutboxNoSaltaAlQueFalla(t *testing.T) {
	db, ctx := testdb.Open(t, "sms"), t.Context()
	w := &fakeWriter{failOn: "b"}
	o := &platform.Outbox{DB: db, Table: "sms.outbox", Writer: w}
	if _, err := db.Exec(`DELETE FROM sms.outbox`); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"a", "b", "c"} {
		if err := platform.Tx(ctx, db, func(tx *sql.Tx) error { return o.Add(ctx, tx, "t", k, map[string]int{"x": 1}) }); err != nil {
			t.Fatal(err)
		}
	}
	if err := o.Flush(ctx); err == nil {
		t.Fatal("esperaba el error de kafka")
	}
	if got := strings.Join(w.sent, ""); got != "a" {
		t.Fatalf("con b caído publicó %q, esperaba solo a", got)
	}
	w.failOn = ""
	if err := o.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if err := o.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(w.sent, ""); got != "abc" {
		t.Fatalf("publicó %q, esperaba abc", got)
	}
}
