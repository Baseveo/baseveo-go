package migrate

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDigestIsTheHexadecimalSHA256OfTheContent(t *testing.T) {
	digest := Digest([]byte("SELECT 1"))

	assert.Equal(t, "e004ebd5b5532a4b85984a62f8ad48a81aa3460c1ca07701f386135d72cdecf5", digest)
}

func TestCompareGivesTheStateOfEachMigration(t *testing.T) {
	tests := []struct {
		name     string
		files    []Migration
		recorded []record
		expected []Entry
	}{
		{
			name:     "a file the database has not applied is pending",
			files:    []Migration{{Version: "0001_a.sql", Digest: "aaa"}},
			expected: []Entry{{Version: "0001_a.sql", State: StatePending, Digest: "aaa"}},
		},
		{
			name:     "a file applied with the same content is applied",
			files:    []Migration{{Version: "0001_a.sql", Digest: "aaa"}},
			recorded: []record{{version: "0001_a.sql", digest: "aaa"}},
			expected: []Entry{{Version: "0001_a.sql", State: StateApplied, Digest: "aaa", RecordedDigest: "aaa"}},
		},
		{
			name:     "a file applied before digests existed is unverified",
			files:    []Migration{{Version: "0001_a.sql", Digest: "aaa"}},
			recorded: []record{{version: "0001_a.sql"}},
			expected: []Entry{{Version: "0001_a.sql", State: StateUnverified, Digest: "aaa"}},
		},
		{
			name:     "a file whose content differs from what was applied is changed",
			files:    []Migration{{Version: "0001_a.sql", Digest: "bbb"}},
			recorded: []record{{version: "0001_a.sql", digest: "aaa"}},
			expected: []Entry{{Version: "0001_a.sql", State: StateChanged, Digest: "bbb", RecordedDigest: "aaa"}},
		},
		{
			name:     "an applied migration without its file is missing, after the files",
			files:    []Migration{{Version: "0002_b.sql", Digest: "bbb"}},
			recorded: []record{{version: "0003_c.sql", digest: "ccc"}, {version: "0001_a.sql"}},
			expected: []Entry{
				{Version: "0002_b.sql", State: StatePending, Digest: "bbb"},
				{Version: "0001_a.sql", State: StateMissing},
				{Version: "0003_c.sql", State: StateMissing, RecordedDigest: "ccc"},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			entries := compare(test.files, test.recorded)

			assert.Equal(t, test.expected, entries)
		})
	}
}

func TestCheckExpectedAcceptsTheConfirmedBatch(t *testing.T) {
	pending := []Migration{{Version: "0001_a.sql", Digest: "aaa"}, {Version: "0002_b.sql", Digest: "bbb"}}

	err := checkExpected(pending, []Migration{{Version: "0001_a.sql", Digest: "aaa"}, {Version: "0002_b.sql", Digest: "bbb"}})

	assert.NoError(t, err)
}

func TestCheckExpectedRefusesABatchThatDiffersFromTheConfirmedOne(t *testing.T) {
	confirmed := []Migration{{Version: "0001_a.sql", Digest: "aaa"}, {Version: "0002_b.sql", Digest: "bbb"}}
	tests := []struct {
		name    string
		pending []Migration
		message string
	}{
		{
			name:    "a file changed after the confirmation",
			pending: []Migration{{Version: "0001_a.sql", Digest: "aaa"}, {Version: "0002_b.sql", Digest: "ddd"}},
			message: "0002_b.sql changed",
		},
		{
			name: "a migration added after the confirmation",
			pending: []Migration{
				{Version: "0001_a.sql", Digest: "aaa"}, {Version: "0002_b.sql", Digest: "bbb"}, {Version: "0003_c.sql", Digest: "ccc"},
			},
			message: "0003_c.sql was not confirmed",
		},
		{
			name:    "the database applied a confirmed migration meanwhile",
			pending: []Migration{{Version: "0002_b.sql", Digest: "bbb"}},
			message: "0001_a.sql is no longer pending",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := checkExpected(test.pending, confirmed)

			require.ErrorIs(t, err, ErrPlanChanged)
			assert.Contains(t, err.Error(), test.message)
		})
	}
}
