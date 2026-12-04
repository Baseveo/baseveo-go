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
