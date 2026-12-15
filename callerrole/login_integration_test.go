//go:build integration

package callerrole_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/baseveo/baseveo-go/callerrole"
)

const (
	loginRole     = "callerrole_tests_login"
	loginPassword = "callerrole-tests-login-password"
	// ownerRole stands for the user that owns a project's tables.
	ownerRole = "callerrole_tests_owner"
)

// setUpLoginRole creates, as the superuser of pool, a NOINHERIT login role member of the three
// request roles, changed by extra statements, and returns a pool connected as it.
func setUpLoginRole(t *testing.T, superuserPool *pgxpool.Pool, extra ...string) *pgxpool.Pool {
	t.Helper()
	dropTestRoles(t.Context(), t, superuserPool)
	// The test's context is already cancelled when cleanups run.
	t.Cleanup(func() { dropTestRoles(context.Background(), t, superuserPool) })
	statements := append([]string{
		"CREATE ROLE " + ownerRole + " NOLOGIN",
		"CREATE TABLE callerrole_tests.owner_secrets (value text)",
		"ALTER TABLE callerrole_tests.owner_secrets OWNER TO " + ownerRole,
		"CREATE ROLE " + loginRole + " LOGIN NOINHERIT PASSWORD '" + loginPassword + "'",
		"GRANT anon, authenticated, service_role TO " + loginRole,
	}, extra...)
	for _, statement := range statements {
		_, err := superuserPool.Exec(t.Context(), statement)
		require.NoError(t, err, statement)
	}

	settings := superuserPool.Config().Copy()
	settings.ConnConfig.User = loginRole
	settings.ConnConfig.Password = loginPassword
	loginPool, err := pgxpool.NewWithConfig(t.Context(), settings)
	require.NoError(t, err)
	t.Cleanup(loginPool.Close)
	return loginPool
}

func dropTestRoles(ctx context.Context, t *testing.T, superuserPool *pgxpool.Pool) {
	t.Helper()
	for _, statement := range []string{
		"DROP TABLE IF EXISTS callerrole_tests.owner_secrets",
		"DROP OWNED BY " + loginRole,
		"DROP ROLE IF EXISTS " + loginRole,
		"DROP ROLE IF EXISTS " + ownerRole,
	} {
		_, err := superuserPool.Exec(ctx, statement)
		var postgresError *pgconn.PgError
		// DROP OWNED fails when the role does not exist yet: there is nothing to drop then.
		if errors.As(err, &postgresError) && postgresError.Code == "42704" {
			continue
		}
		require.NoError(t, err, statement)
	}
}

func TestCheckLoginRoleAcceptsARoleThatOnlyReachesTheRequestRoles(t *testing.T) {
	loginPool := setUpLoginRole(t, connect(t))

	err := callerrole.CheckLoginRole(t.Context(), loginPool)

	require.NoError(t, err)
}

func TestCheckLoginRoleRefusesARoleThatCanReachMore(t *testing.T) {
	tests := []struct {
		name            string
		extra           []string
		expectedProblem string
	}{
		{name: "inherits", extra: []string{"ALTER ROLE " + loginRole + " INHERIT"}, expectedProblem: "INHERIT"},
		{name: "member of the owner", extra: []string{"GRANT " + ownerRole + " TO " + loginRole}, expectedProblem: "a member of " + ownerRole},
		{name: "owner of a table", extra: []string{"ALTER TABLE callerrole_tests.owner_secrets OWNER TO " + loginRole}, expectedProblem: "the owner of schemas or tables"},
		{name: "bypasses row level security", extra: []string{"ALTER ROLE " + loginRole + " BYPASSRLS"}, expectedProblem: "BYPASSRLS"},
		{name: "missing a request role", extra: []string{"REVOKE anon FROM " + loginRole}, expectedProblem: "not a member of anon"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			loginPool := setUpLoginRole(t, connect(t), test.extra...)

			err := callerrole.CheckLoginRole(t.Context(), loginPool)

			require.ErrorIs(t, err, callerrole.ErrUnsafeLoginRole)
			assert.Contains(t, err.Error(), test.expectedProblem)
		})
	}
}

func TestCheckLoginRoleRefusesASuperuser(t *testing.T) {
	superuserPool := connect(t)

	err := callerrole.CheckLoginRole(t.Context(), superuserPool)

	require.ErrorIs(t, err, callerrole.ErrUnsafeLoginRole)
	assert.Contains(t, err.Error(), "a superuser")
}

func TestResetRoleInARequestReachesOnlyTheLoginRole(t *testing.T) {
	loginPool := setUpLoginRole(t, connect(t))
	var currentUser string

	err := callerrole.Run(t.Context(), loginPool, callerrole.Caller{Role: callerrole.Anonymous}, time.Second, func(transaction pgx.Tx) error {
		if _, err := transaction.Exec(t.Context(), "RESET ROLE"); err != nil {
			return err
		}
		if err := transaction.QueryRow(t.Context(), "SELECT current_user").Scan(&currentUser); err != nil {
			return err
		}
		_, err := transaction.Exec(t.Context(), "SELECT value FROM callerrole_tests.owner_secrets")
		return err
	})

	assert.Equal(t, loginRole, currentUser)
	var postgresError *pgconn.PgError
	require.ErrorAs(t, err, &postgresError)
	assert.Equal(t, "42501", postgresError.Code, "permission denied")
}

func TestARequestCannotSwitchToTheOwner(t *testing.T) {
	loginPool := setUpLoginRole(t, connect(t))

	err := callerrole.Run(t.Context(), loginPool, callerrole.Caller{Role: callerrole.Anonymous}, time.Second, func(transaction pgx.Tx) error {
		_, err := transaction.Exec(t.Context(), "SET ROLE "+ownerRole)
		return err
	})

	var postgresError *pgconn.PgError
	require.ErrorAs(t, err, &postgresError)
	assert.Equal(t, "42501", postgresError.Code, "permission denied")
}
