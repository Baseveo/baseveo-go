//go:build integration

package callerrole_test

import (
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/baseveo/baseveo-go/callerrole"
	"github.com/baseveo/baseveo-go/migrate"
)

func connect(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("BASEVEO_GO_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("BASEVEO_GO_TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(t.Context(), url)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	require.NoError(t, migrate.Run(t.Context(), pool, migrate.Plan{Schema: "callerrole_tests", Files: fstest.MapFS{}, EnsureRoles: true}))
	return pool
}

func TestRunExposesTheCallerToPolicies(t *testing.T) {
	pool := connect(t)
	caller := callerrole.Caller{Role: "authenticated", UserID: "00000000-0000-4000-8000-00000000000a"}

	var role, currentUser, userID string
	err := callerrole.Run(t.Context(), pool, caller, time.Second, func(transaction pgx.Tx) error {
		return transaction.QueryRow(t.Context(), "SELECT baseveo.role(), current_user, baseveo.user_id()::text").Scan(&role, &currentUser, &userID)
	})

	require.NoError(t, err)
	assert.Equal(t, "authenticated", role)
	assert.Equal(t, "authenticated", currentUser)
	assert.Equal(t, caller.UserID, userID)
}

func TestRunExposesTheCallersMetadataToPolicies(t *testing.T) {
	pool := connect(t)
	caller := callerrole.Caller{
		Role: "authenticated", UserID: "00000000-0000-4000-8000-00000000000a",
		UserMetadata: `{"name":"Alice"}`, AppMetadata: `{"plan":"pro"}`,
	}

	var name, plan string
	err := callerrole.Run(t.Context(), pool, caller, time.Second, func(transaction pgx.Tx) error {
		return transaction.QueryRow(t.Context(), "SELECT baseveo.user_metadata()->>'name', baseveo.app_metadata()->>'plan'").Scan(&name, &plan)
	})

	require.NoError(t, err)
	assert.Equal(t, "Alice", name)
	assert.Equal(t, "pro", plan)
}

func TestRunGivesEmptyMetadataToACallerWithoutToken(t *testing.T) {
	pool := connect(t)

	var userMetadata, appMetadata string
	err := callerrole.Run(t.Context(), pool, callerrole.Caller{Role: "anon"}, time.Second, func(transaction pgx.Tx) error {
		return transaction.QueryRow(t.Context(), "SELECT baseveo.user_metadata()::text, baseveo.app_metadata()::text").Scan(&userMetadata, &appMetadata)
	})

	require.NoError(t, err)
	assert.Equal(t, "{}", userMetadata)
	assert.Equal(t, "{}", appMetadata)
}

func TestRunExposesTheClaimsOfTheTokenToPolicies(t *testing.T) {
	tests := []struct {
		name                string
		claims              string
		expectedAAL         *string
		expectedIsAnonymous bool
		expectedClaims      string
	}{
		{name: "second factor", claims: `{"aal":"aal2","session_id":"s1"}`, expectedAAL: pointer("aal2"), expectedClaims: `{"aal": "aal2", "session_id": "s1"}`},
		{name: "anonymous user", claims: `{"aal":"aal1","is_anonymous":true}`, expectedAAL: pointer("aal1"), expectedIsAnonymous: true, expectedClaims: `{"aal": "aal1", "is_anonymous": true}`},
		{name: "token issued before the aal claim", claims: `{"session_id":"s1"}`, expectedAAL: pointer("aal1"), expectedClaims: `{"session_id": "s1"}`},
		{name: "no token", claims: ``, expectedClaims: `{}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pool := connect(t)
			caller := callerrole.Caller{Role: "authenticated", UserID: "00000000-0000-4000-8000-00000000000a", Claims: test.claims}

			var aal *string
			var isAnonymous bool
			var claims string
			err := callerrole.Run(t.Context(), pool, caller, time.Second, func(transaction pgx.Tx) error {
				return transaction.QueryRow(t.Context(), "SELECT baseveo.aal(), baseveo.is_anonymous(), baseveo.jwt()::text").Scan(&aal, &isAnonymous, &claims)
			})

			require.NoError(t, err)
			assert.Equal(t, test.expectedAAL, aal)
			assert.Equal(t, test.expectedIsAnonymous, isAnonymous)
			assert.Equal(t, test.expectedClaims, claims)
		})
	}
}

func pointer(value string) *string {
	return &value
}

func TestRunLeavesNothingBehindInThePool(t *testing.T) {
	pool := connect(t)
	require.NoError(t, callerrole.Run(t.Context(), pool, callerrole.Caller{Role: "anon"}, time.Second, func(pgx.Tx) error { return nil }))

	var currentUser string
	var role *string
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT current_user, baseveo.role()").Scan(&currentUser, &role))

	assert.NotEqual(t, "anon", currentUser)
	assert.Nil(t, role)
}

func TestRunRefusesUnknownRolesBeforeTouchingTheDatabase(t *testing.T) {
	pool := connect(t)

	err := callerrole.Run(t.Context(), pool, callerrole.Caller{Role: "postgres"}, time.Second, func(pgx.Tx) error { return nil })

	assert.ErrorIs(t, err, callerrole.ErrUnknownRole)
}
