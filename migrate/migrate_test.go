package migrate_test

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/baseveo/baseveo-go/migrate"
)

func TestVersionsListsSQLFilesInApplyOrder(t *testing.T) {
	files := fstest.MapFS{
		"0002_objects.sql":    {Data: []byte("SELECT 2")},
		"0001_buckets.sql":    {Data: []byte("SELECT 1")},
		"README.md":           {Data: []byte("notes")},
		"drafts/0003_new.sql": {Data: []byte("SELECT 3")},
	}

	versions, err := migrate.Versions(migrate.Plan{Schema: "storage", Files: files})

	require.NoError(t, err)
	assert.Equal(t, []string{"0001_buckets.sql", "0002_objects.sql"}, versions)
}

func TestVersionsRejectsPlansThatCannotRun(t *testing.T) {
	tests := []struct {
		name string
		plan migrate.Plan
	}{
		{name: "empty schema", plan: migrate.Plan{Schema: "", Files: fstest.MapFS{}}},
		{name: "schema with quotes", plan: migrate.Plan{Schema: `storage"; DROP TABLE x; --`, Files: fstest.MapFS{}}},
		{name: "uppercase schema", plan: migrate.Plan{Schema: "Storage", Files: fstest.MapFS{}}},
		{name: "no files", plan: migrate.Plan{Schema: "storage"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := migrate.Versions(test.plan)

			assert.ErrorIs(t, err, migrate.ErrInvalidPlan)
		})
	}
}
