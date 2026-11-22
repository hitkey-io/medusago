// Package testdb removes the databases that the integration tests create.
//
// The harnesses (http-diff, modules-diff, db-generate) create one database per
// scenario or case. Without a cleanup they pile up in the reference Postgres
// (thousands of them after a few full runs). DropWhenDone registers the
// removal at the end of a test:
//
//   - a test that passed drops its database;
//   - a test that failed keeps it, so the data can be inspected;
//   - MEDUSA_TEST_KEEP_DB=true keeps every database (for dbcmp-style
//     comparisons against the databases of a recording).
package testdb

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// KeepEnv is the environment variable that turns the cleanup off.
const KeepEnv = "MEDUSA_TEST_KEEP_DB"

// DropWhenDone drops the database name through the admin connection when the
// test (and the cleanups registered after this call) are done. Register it
// right after the database is created, before the cleanups that close its
// connections: cleanups run in reverse order, and the drop forces any
// remaining connection closed anyway.
func DropWhenDone(t *testing.T, adminURL, name string) {
	t.Helper()
	t.Cleanup(func() {
		if os.Getenv(KeepEnv) == "true" {
			return
		}
		if t.Failed() {
			t.Logf("keeping database %s for inspection (the test failed)", name)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		conn, err := pgx.Connect(ctx, adminURL)
		if err != nil {
			t.Logf("cleanup: cannot connect to drop database %s: %v", name, err)
			return
		}
		defer conn.Close(ctx)
		// name is built by the tests (prefix + a scenario or case name), but it is
		// quoted anyway.
		if _, err := conn.Exec(ctx, "drop database if exists "+pgx.Identifier{name}.Sanitize()+" with (force)"); err != nil {
			t.Logf("cleanup: cannot drop database %s: %v", name, err)
		}
	})
}
