package db_test

import (
	"context"
	"errors"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hitkey-io/medusago/integration-tests/testdb"
	saleschannelworkflows "github.com/hitkey-io/medusago/packages/core/core-flows/src/sales-channel/workflows"
	"github.com/hitkey-io/medusago/packages/core/framework/src/config"
	typescommon "github.com/hitkey-io/medusago/packages/core/types/src/common"
	"github.com/hitkey-io/medusago/packages/core/utils/src/dal"
	"github.com/hitkey-io/medusago/packages/medusa/src/commands/db"
)

// TestProjectMigrationScripts runs db:migrate with project migration scripts:
// they run once, after the scripts of MedusaGo, in name order, with the
// container of the loaded application, and a failed script runs again.
func TestProjectMigrationScripts(t *testing.T) {
	admin := os.Getenv("MEDUSA_TEST_PG_ADMIN_URL")
	if admin == "" {
		t.Skip("MEDUSA_TEST_PG_ADMIN_URL is not set (e.g. postgres://postgres:postgres@localhost:54329/postgres)")
	}
	name := os.Getenv("MEDUSA_TEST_DB_PREFIX") + "medusa_project_scripts_go"
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{"drop database if exists " + name + " with (force)", "create database " + name} {
		if _, err := conn.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	conn.Close(ctx)
	testdb.DropWhenDone(t, admin, name)

	u, _ := url.Parse(admin)
	u.Path = "/" + name
	cfg := config.DefineConfig(config.InputConfig{ProjectConfig: config.ProjectConfig{DatabaseURL: u.String()}})

	var calls []string
	failSecond := true
	scripts := map[string]typescommon.ExecScript{
		"b-second.ts": func(ctx context.Context, args typescommon.ExecArgs) error {
			calls = append(calls, "b-second.ts")
			if failSecond {
				return errors.New("second script failed")
			}
			return nil
		},
		"a-first.ts": func(ctx context.Context, args typescommon.ExecArgs) error {
			calls = append(calls, "a-first.ts")
			r := dal.NewRecord()
			r.Set("name", "Seeded Channel")
			_, err := saleschannelworkflows.CreateSalesChannelsWorkflow.Run(ctx, args.Container, saleschannelworkflows.CreateSalesChannelsInput{SalesChannelsData: []*dal.Record{r}})
			return err
		},
	}
	opts := db.MigrateOptions{Project: db.ProjectScripts{Scripts: scripts}}

	if err := db.Migrate(ctx, cfg, opts); err == nil || err.Error() != "second script failed" {
		t.Fatalf("first run: want the error of the second script, got %v", err)
	}
	if want := []string{"a-first.ts", "b-second.ts"}; !equal(calls, want) {
		t.Fatalf("first run calls = %v, want %v", calls, want)
	}

	c, err := pgx.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	count := func(sql string) int {
		t.Helper()
		var n int
		if err := c.QueryRow(ctx, sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// The core scripts ran first; the project scripts are recorded by name.
	if n := count(`select count(*) from script_migrations where script_name = 'migrate-product-shipping-profile.js' and finished_at is not null`); n != 1 {
		t.Fatalf("core script not finished: %d", n)
	}
	if n := count(`select count(*) from script_migrations where script_name = 'a-first.ts' and finished_at is not null`); n != 1 {
		t.Fatalf("a-first.ts not finished: %d", n)
	}
	if n := count(`select count(*) from script_migrations where script_name = 'b-second.ts' and finished_at is null`); n != 1 {
		t.Fatalf("b-second.ts should be recorded without finished_at: %d", n)
	}
	if n := count(`select count(*) from sales_channel where name = 'Seeded Channel'`); n != 1 {
		t.Fatalf("seeded channels = %d, want 1", n)
	}
	// Like MedusaAppLoader().load() upstream, loading the application for the
	// scripts does not create the default store and sales channel.
	if n := count(`select count(*) from store`); n != 0 {
		t.Fatalf("stores = %d, want 0 (createDefaultsWorkflow must not run)", n)
	}

	// The failed script runs again; the finished one does not.
	calls = nil
	failSecond = false
	if err := db.Migrate(ctx, cfg, opts); err != nil {
		t.Fatal(err)
	}
	if want := []string{"b-second.ts"}; !equal(calls, want) {
		t.Fatalf("second run calls = %v, want %v", calls, want)
	}
	calls = nil
	if err := db.RunMigrationScripts(ctx, cfg, opts.Project); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Fatalf("third run calls = %v, want none", calls)
	}
	if n := count(`select count(*) from script_migrations where script_name in ('a-first.ts', 'b-second.ts') and finished_at is not null`); n != 2 {
		t.Fatalf("finished project scripts = %d, want 2", n)
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
