// Package testdb abre la base que levanta scripts/test.sh.
package testdb

import (
	"database/sql"
	"os"
	"testing"

	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/platform"
)

// Open abre la base de scripts/test.sh con el usuario del módulo; sin ese
// script, el test se saltea.
func Open(t *testing.T, user string) *sql.DB {
	t.Helper()
	addr := os.Getenv("TEST_PG")
	if addr == "" {
		t.Skip("necesita Postgres: scripts/test.sh")
	}
	db := platform.OpenDB("postgres://" + user + ":" + user + "@" + addr + "/ops?sslmode=disable")
	t.Cleanup(func() { db.Close() })
	return db
}
