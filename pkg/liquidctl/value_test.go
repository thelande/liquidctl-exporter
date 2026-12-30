package liquidctl

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ptrTo[T any](v T) *T { return &v }

func TestValueToString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		value    *Value
		expected string
	}{
		{name: "nil receiver", value: nil, expected: ""},
		{name: "empty value", value: &Value{}, expected: ""},
		{name: "bool true", value: &Value{Bool: ptrTo(true)}, expected: "true"},
		{name: "bool false", value: &Value{Bool: ptrTo(false)}, expected: "false"},
		{name: "integer positive", value: &Value{Integer: ptrTo(int64(1200))}, expected: "1200"},
		{name: "integer negative", value: &Value{Integer: ptrTo(int64(-42))}, expected: "-42"},
		{name: "float formats with six decimal places", value: &Value{Float: ptrTo(23.5)}, expected: "23.500000"},
		{name: "string passes through unchanged", value: &Value{String: ptrTo("Kraken2")}, expected: "Kraken2"},
		{name: "empty string", value: &Value{String: ptrTo("")}, expected: ""},
		{name: "bool takes precedence over float", value: &Value{Bool: ptrTo(true), Float: ptrTo(1.5)}, expected: "true"},
		{name: "float takes precedence over integer", value: &Value{Float: ptrTo(1.5), Integer: ptrTo(int64(2))}, expected: "1.500000"},
		{name: "integer takes precedence over string", value: &Value{Integer: ptrTo(int64(7)), String: ptrTo("x")}, expected: "7"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			is := assert.New(t)

			is.Equal(tt.expected, tt.value.ToString())
		})
	}
}

func TestValueUnmarshalJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		wantErr string
		check   func(t *testing.T, v *Value)
	}{
		{
			name:  "integer populates Integer only",
			input: `42`,
			check: func(t *testing.T, v *Value) {
				require.NotNil(t, v.Integer)
				is := assert.New(t)
				is.Equal(int64(42), *v.Integer)
				is.Nil(v.Float)
				is.Nil(v.Bool)
				is.Nil(v.String)
			},
		},
		{
			name:  "negative integer",
			input: `-7`,
			check: func(t *testing.T, v *Value) {
				require.NotNil(t, v.Integer)
				is := assert.New(t)
				is.Equal(int64(-7), *v.Integer)
			},
		},
		{
			name:  "float populates Float only",
			input: `24.5`,
			check: func(t *testing.T, v *Value) {
				require.NotNil(t, v.Float)
				is := assert.New(t)
				is.InDelta(24.5, *v.Float, 1e-9)
				is.Nil(v.Integer)
				is.Nil(v.Bool)
				is.Nil(v.String)
			},
		},
		{
			name:  "bool true populates Bool only",
			input: `true`,
			check: func(t *testing.T, v *Value) {
				require.NotNil(t, v.Bool)
				is := assert.New(t)
				is.True(*v.Bool)
				is.Nil(v.Integer)
				is.Nil(v.Float)
				is.Nil(v.String)
			},
		},
		{
			name:  "bool false populates Bool only",
			input: `false`,
			check: func(t *testing.T, v *Value) {
				require.NotNil(t, v.Bool)
				is := assert.New(t)
				is.False(*v.Bool)
			},
		},
		{
			name:  "string populates String only",
			input: `"Kraken2"`,
			check: func(t *testing.T, v *Value) {
				require.NotNil(t, v.String)
				is := assert.New(t)
				is.Equal("Kraken2", *v.String)
				is.Nil(v.Integer)
				is.Nil(v.Float)
				is.Nil(v.Bool)
			},
		},
		{
			name:  "null leaves all fields nil without error",
			input: `null`,
			check: func(t *testing.T, v *Value) {
				is := assert.New(t)
				is.Nil(v.Integer)
				is.Nil(v.Float)
				is.Nil(v.Bool)
				is.Nil(v.String)
			},
		},
		{
			name:    "object is rejected",
			input:   `{"key": "value"}`,
			wantErr: "Union does not contain object",
		},
		{
			name:    "array is rejected",
			input:   `[1, 2]`,
			wantErr: "Union does not contain array",
		},
		{
			name:    "malformed JSON is rejected",
			input:   `not-json`,
			wantErr: "invalid character",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			is := assert.New(t)

			var v Value
			err := json.Unmarshal([]byte(tt.input), &v)
			if tt.wantErr != "" {
				is.Error(err)
				is.ErrorContains(err, tt.wantErr)
				return
			}

			require.NoError(t, err)
			if tt.check != nil {
				tt.check(t, &v)
			}
		})
	}
}

func TestValueUnmarshalJSONResetsPreviousValue(t *testing.T) {
	t.Parallel()
	is := assert.New(t)

	// A Value reused across unmarshals must not retain the previous type:
	// unmarshalUnion clears all pointer fields before inspecting the token.
	var v Value
	require.NoError(t, json.Unmarshal([]byte(`42`), &v))
	require.NotNil(t, v.Integer)

	require.NoError(t, json.Unmarshal([]byte(`"text"`), &v))
	is.Nil(v.Integer, "previous Integer must be cleared")
	is.Nil(v.Float)
	is.Nil(v.Bool)
	require.NotNil(t, v.String)
	is.Equal("text", *v.String)
}

func TestLiquidCtlStatusFieldUnmarshalJSON(t *testing.T) {
	t.Parallel()
	is := assert.New(t)

	var field LiquidCtlStatusField
	err := json.Unmarshal([]byte(`{"key": "sync temp", "value": 24.5, "unit": "\u00b0C"}`), &field)
	require.NoError(t, err)

	is.Equal("sync temp", field.Key)
	is.Equal("\u00b0C", field.Unit)
	require.NotNil(t, field.Value)
	require.NotNil(t, field.Value.Float)
	is.InDelta(24.5, *field.Value.Float, 1e-9)
	is.Equal("24.500000", field.Value.ToString())
}
