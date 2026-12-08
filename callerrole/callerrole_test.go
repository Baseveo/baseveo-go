package callerrole_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/baseveo/baseveo-go/callerrole"
)

func TestCheckAcceptsTheAPIRoles(t *testing.T) {
	tests := []struct {
		name   string
		caller callerrole.Caller
	}{
		{name: "anonymous", caller: callerrole.Caller{Role: "anon"}},
		{name: "service role", caller: callerrole.Caller{Role: "service_role"}},
		{name: "signed-in user", caller: callerrole.Caller{Role: "authenticated", UserID: "alice-id"}},
		{name: "signed-in user with metadata", caller: callerrole.Caller{
			Role: "authenticated", UserID: "alice-id", UserMetadata: `{"name":"Alice"}`, AppMetadata: `{"plan":"pro"}`,
		}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.caller.Check()

			assert.NoError(t, err)
		})
	}
}

func TestCheckRefusesAnythingElse(t *testing.T) {
	tests := []struct {
		name   string
		caller callerrole.Caller
	}{
		{name: "authenticated without user", caller: callerrole.Caller{Role: "authenticated"}},
		{name: "database owner", caller: callerrole.Caller{Role: "postgres"}},
		{name: "empty role", caller: callerrole.Caller{}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.caller.Check()

			assert.ErrorIs(t, err, callerrole.ErrUnknownRole)
		})
	}
}

func TestCheckRefusesMetadataThatIsNotAnObject(t *testing.T) {
	tests := []struct {
		name   string
		caller callerrole.Caller
	}{
		{name: "user metadata as an array", caller: callerrole.Caller{Role: "anon", UserMetadata: `[1]`}},
		{name: "app metadata as null", caller: callerrole.Caller{Role: "anon", AppMetadata: `null`}},
		{name: "broken JSON", caller: callerrole.Caller{Role: "anon", AppMetadata: `{"plan":`}},
		{name: "claims as a string", caller: callerrole.Caller{Role: "anon", Claims: `"aal2"`}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.caller.Check()

			assert.ErrorIs(t, err, callerrole.ErrInvalidMetadata)
		})
	}
}
