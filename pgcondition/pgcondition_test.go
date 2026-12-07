package pgcondition_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/baseveo/baseveo-go/pgcondition"
)

func TestNamesACodeAsThePostgresManualDoes(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		expected string
	}{
		{name: "missing table", code: "42P01", expected: "undefined_table"},
		{name: "missing column", code: "42703", expected: "undefined_column"},
		{name: "syntax error", code: "42601", expected: "syntax_error"},
		{name: "bad text for a type", code: "22P02", expected: "invalid_text_representation"},
		{name: "upsert naming a row twice", code: "21000", expected: "cardinality_violation"},
		{name: "duplicate key", code: "23505", expected: "unique_violation"},
		{name: "missing privilege", code: "42501", expected: "insufficient_privilege"},
		{name: "exception raised by a function", code: "P0001", expected: "raise_exception"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			name := pgcondition.Name(test.code)

			assert.Equal(t, test.expected, name)
		})
	}
}

func TestNamesTheClassOfACodeWithoutANameOfItsOwn(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		expected string
	}{
		{name: "data exception", code: "22999", expected: "data_exception"},
		{name: "integrity constraint", code: "23999", expected: "integrity_constraint_violation"},
		{name: "internal error", code: "XX000", expected: "internal_error"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			name := pgcondition.Name(test.code)

			assert.Equal(t, test.expected, name)
		})
	}
}

func TestNamesNothingForAnUnknownCode(t *testing.T) {
	tests := []struct {
		name string
		code string
	}{
		{name: "unknown class", code: "ZZ999"},
		{name: "too short", code: "22"},
		{name: "empty", code: ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			name := pgcondition.Name(test.code)

			assert.Empty(t, name)
		})
	}
}
