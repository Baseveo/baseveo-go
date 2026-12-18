//go:build integration

package migrate_test

import (
	"context"
	"os"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/baseveo/baseveo-go/migrate"
)

// connect opens the disposable database named by BASEVEO_GO_TEST_DATABASE_URL and drops what
// earlier runs left, so each test starts from the same state.
func connect(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("BASEVEO_GO_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("BASEVEO_GO_TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(t.Context(), url)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	_, err = pool.Exec(t.Context(), "DROP SCHEMA IF EXISTS first_service, second_service CASCADE")
	require.NoError(t, err)
	return pool
}

func TestRunAppliesEachMigrationOnce(t *testing.T) {
	pool := connect(t)
	plan := migrate.Plan{Schema: "first_service", Files: fstest.MapFS{
		"0001_counter.sql": {Data: []byte("CREATE TABLE first_service.counter (value int); INSERT INTO first_service.counter VALUES (1);")},
	}}

	require.NoError(t, migrate.Run(t.Context(), pool, plan))
	require.NoError(t, migrate.Run(t.Context(), pool, plan))

	var rows int
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT count(*) FROM first_service.counter").Scan(&rows))
	assert.Equal(t, 1, rows)
}

func TestRunAppliesNothingWhenOneMigrationFails(t *testing.T) {
	pool := connect(t)
	plan := migrate.Plan{Schema: "first_service", Files: fstest.MapFS{
		"0001_table.sql":  {Data: []byte("CREATE TABLE first_service.kept (value int);")},
		"0002_broken.sql": {Data: []byte("SELECT * FROM missing_table;")},
	}}

	err := migrate.Run(t.Context(), pool, plan)

	require.Error(t, err)
	var exists bool
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT to_regclass('first_service.kept') IS NOT NULL").Scan(&exists))
	assert.False(t, exists)
}

func TestServicesStartingTogetherBothGetTheRoles(t *testing.T) {
	pool := connect(t)
	plans := []migrate.Plan{
		{Schema: "first_service", Files: fstest.MapFS{}, EnsureRoles: true},
		{Schema: "second_service", Files: fstest.MapFS{}, EnsureRoles: true},
	}

	group, ctx := errgroup.WithContext(t.Context())
	for _, plan := range plans {
		group.Go(func() error { return migrate.Run(ctx, pool, plan) })
	}
	require.NoError(t, group.Wait())

	var roles int
	require.NoError(t, pool.QueryRow(context.Background(),
		"SELECT count(*) FROM pg_roles WHERE rolname IN ('anon', 'authenticated', 'service_role')").Scan(&roles))
	assert.Equal(t, 3, roles)
	var userID *string
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT baseveo.user_id()::text").Scan(&userID))
	assert.Nil(t, userID)
}

// counterPlan applies 0001_counter.sql, which fails if it runs twice, and the given extra files.
func counterPlan(extra fstest.MapFS) migrate.Plan {
	files := fstest.MapFS{
		"0001_counter.sql": {Data: []byte("CREATE TABLE first_service.counter (value int); INSERT INTO first_service.counter VALUES (1);")},
	}
	for name, file := range extra {
		files[name] = file
	}
	return migrate.Plan{Schema: "first_service", Files: files}
}

func recordedDigests(t *testing.T, pool *pgxpool.Pool) map[string]*string {
	t.Helper()
	rows, err := pool.Query(t.Context(), "SELECT version, sha256 FROM first_service.schema_migrations")
	require.NoError(t, err)
	digests := map[string]*string{}
	for rows.Next() {
		var version string
		var digest *string
		require.NoError(t, rows.Scan(&version, &digest))
		digests[version] = digest
	}
	require.NoError(t, rows.Err())
	return digests
}

func tableExists(t *testing.T, pool *pgxpool.Pool, name string) bool {
	t.Helper()
	var exists bool
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT to_regclass($1) IS NOT NULL", name).Scan(&exists))
	return exists
}

func TestRunRecordsTheDigestOfWhatItApplied(t *testing.T) {
	pool := connect(t)
	plan := counterPlan(nil)

	require.NoError(t, migrate.Run(t.Context(), pool, plan))
	require.NoError(t, migrate.Run(t.Context(), pool, plan))

	digest := migrate.Digest(plan.Files.(fstest.MapFS)["0001_counter.sql"].Data)
	assert.Equal(t, map[string]*string{"0001_counter.sql": &digest}, recordedDigests(t, pool))
}

func TestAChangedMigrationStopsTheNextOnesFromApplying(t *testing.T) {
	pool := connect(t)
	require.NoError(t, migrate.Run(t.Context(), pool, counterPlan(nil)))
	changed := counterPlan(fstest.MapFS{"0002_next.sql": {Data: []byte("CREATE TABLE first_service.next (id int);")}})
	changed.Files.(fstest.MapFS)["0001_counter.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE first_service.counter (value bigint);")}

	err := migrate.Run(t.Context(), pool, changed)

	require.ErrorIs(t, err, migrate.ErrChanged)
	assert.Contains(t, err.Error(), "0001_counter.sql")
	assert.False(t, tableExists(t, pool, "first_service.next"))
	assert.Len(t, recordedDigests(t, pool), 1)
}

func TestMigrationsAppliedBeforeDigestsStayUnverified(t *testing.T) {
	pool := connect(t)
	_, err := pool.Exec(t.Context(), `
		CREATE SCHEMA first_service;
		CREATE TABLE first_service.schema_migrations (version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now());
		CREATE TABLE first_service.counter (value int);
		INSERT INTO first_service.counter VALUES (1);
		INSERT INTO first_service.schema_migrations (version) VALUES ('0001_counter.sql');`)
	require.NoError(t, err)
	plan := counterPlan(fstest.MapFS{"0002_next.sql": {Data: []byte("CREATE TABLE first_service.next (id int);")}})

	require.NoError(t, migrate.Run(t.Context(), pool, plan))
	entries, statusErr := migrate.Status(t.Context(), pool, plan)

	require.NoError(t, statusErr)
	digests := recordedDigests(t, pool)
	assert.Nil(t, digests["0001_counter.sql"])
	assert.NotNil(t, digests["0002_next.sql"])
	assert.Equal(t, []migrate.State{migrate.StateUnverified, migrate.StateApplied},
		[]migrate.State{entries[0].State, entries[1].State})
}

func TestARetryAfterAFailedMigrationRecordsTheFixedContent(t *testing.T) {
	pool := connect(t)
	broken := counterPlan(fstest.MapFS{"0002_next.sql": {Data: []byte("SELECT * FROM missing_table;")}})
	require.Error(t, migrate.Run(t.Context(), pool, broken))
	fixed := counterPlan(fstest.MapFS{"0002_next.sql": {Data: []byte("CREATE TABLE first_service.next (id int);")}})

	require.NoError(t, migrate.Run(t.Context(), pool, fixed))

	digest := migrate.Digest([]byte("CREATE TABLE first_service.next (id int);"))
	assert.Equal(t, &digest, recordedDigests(t, pool)["0002_next.sql"])
}

func TestTwoStartsAtOnceApplyEachMigrationOnce(t *testing.T) {
	pool := connect(t)
	plan := counterPlan(nil)

	group, ctx := errgroup.WithContext(t.Context())
	for range 2 {
		group.Go(func() error { return migrate.Run(ctx, pool, plan) })
	}
	require.NoError(t, group.Wait())

	var rows int
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT count(*) FROM first_service.counter").Scan(&rows))
	assert.Equal(t, 1, rows)
	assert.NotNil(t, recordedDigests(t, pool)["0001_counter.sql"])
}

func TestRunAppliesTheConfirmedBatch(t *testing.T) {
	pool := connect(t)
	plan := counterPlan(nil)
	plan.Expected = []migrate.Migration{{Version: "0001_counter.sql", Digest: migrate.Digest(plan.Files.(fstest.MapFS)["0001_counter.sql"].Data)}}

	require.NoError(t, migrate.Run(t.Context(), pool, plan))

	assert.True(t, tableExists(t, pool, "first_service.counter"))
}

func TestRunRefusesABatchThatChangedSinceItWasConfirmed(t *testing.T) {
	counter := migrate.Digest(counterPlan(nil).Files.(fstest.MapFS)["0001_counter.sql"].Data)
	tests := []struct {
		name          string
		before        func(t *testing.T, pool *pgxpool.Pool)
		files         fstest.MapFS
		message       string
		counterExists bool
	}{
		{
			name:    "a file changed",
			files:   fstest.MapFS{"0001_counter.sql": {Data: []byte("CREATE TABLE first_service.counter (value bigint);")}},
			message: "0001_counter.sql changed",
		},
		{
			name:    "a migration was added",
			files:   fstest.MapFS{"0002_next.sql": {Data: []byte("CREATE TABLE first_service.next (id int);")}},
			message: "0002_next.sql was not confirmed",
		},
		{
			name: "the database applied it meanwhile",
			before: func(t *testing.T, pool *pgxpool.Pool) {
				require.NoError(t, migrate.Run(t.Context(), pool, counterPlan(nil)))
			},
			message:       "0001_counter.sql is no longer pending",
			counterExists: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pool := connect(t)
			if test.before != nil {
				test.before(t, pool)
			}
			plan := counterPlan(test.files)
			plan.Expected = []migrate.Migration{{Version: "0001_counter.sql", Digest: counter}}

			err := migrate.Run(t.Context(), pool, plan)

			require.ErrorIs(t, err, migrate.ErrPlanChanged)
			assert.Contains(t, err.Error(), test.message)
			assert.False(t, tableExists(t, pool, "first_service.next"))
			assert.Equal(t, test.counterExists, tableExists(t, pool, "first_service.counter"))
		})
	}
}

func TestStatusReadsWithoutWriting(t *testing.T) {
	pool := connect(t)
	plan := counterPlan(nil)

	entries, err := migrate.Status(t.Context(), pool, plan)

	require.NoError(t, err)
	assert.Equal(t, []migrate.Entry{{
		Version: "0001_counter.sql", State: migrate.StatePending,
		Digest: migrate.Digest(plan.Files.(fstest.MapFS)["0001_counter.sql"].Data),
	}}, entries)
	var schemaExists bool
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT to_regnamespace('first_service') IS NOT NULL").Scan(&schemaExists))
	assert.False(t, schemaExists)
}

func TestStatusShowsAChangedMigration(t *testing.T) {
	pool := connect(t)
	require.NoError(t, migrate.Run(t.Context(), pool, counterPlan(nil)))
	changed := counterPlan(nil)
	changed.Files.(fstest.MapFS)["0001_counter.sql"] = &fstest.MapFile{Data: []byte("SELECT 1")}

	entries, err := migrate.Status(t.Context(), pool, changed)

	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, migrate.StateChanged, entries[0].State)
}
