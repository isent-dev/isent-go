package isent

import (
	"bytes"
	"encoding/json"
)

// Ptr returns a pointer to v, for optional request fields: CreateDomainParams{OpenTracking: isent.Ptr(true)}.
func Ptr[T any](v T) *T { return &v }

// String returns a pointer to s, for optional string fields.
func String(s string) *string { return &s }

// Bool returns a pointer to b, for optional boolean fields.
func Bool(b bool) *bool { return &b }

// Int returns a pointer to n, for optional integer fields.
func Int(n int) *int { return &n }

// Nullable is a request field that can be left out, set to a value, or set to JSON null (to clear it). The zero
// value is left out of the request. Build one with Value or Null:
//
//	isent.UpdateContactParams{LastName: isent.Null[string]()}      // clears last_name
//	isent.UpdateContactParams{FirstName: isent.Value("Amira")}     // sets first_name
type Nullable[T any] struct {
	value T
	valid bool // false: null
	set   bool // false: left out
}

// Value returns a Nullable set to v.
func Value[T any](v T) Nullable[T] { return Nullable[T]{value: v, valid: true, set: true} }

// Null returns a Nullable set to JSON null.
func Null[T any]() Nullable[T] { return Nullable[T]{set: true} }

// IsZero reports whether the field is left out (the json omitzero option uses it).
func (n Nullable[T]) IsZero() bool { return !n.set }

// IsNull reports whether the field is set to null.
func (n Nullable[T]) IsNull() bool { return n.set && !n.valid }

// Get returns the value and whether there is one (false when left out or null).
func (n Nullable[T]) Get() (T, bool) { return n.value, n.valid }

// MarshalJSON encodes the value, or null.
func (n Nullable[T]) MarshalJSON() ([]byte, error) {
	if !n.valid {
		return []byte("null"), nil
	}
	return json.Marshal(n.value)
}

// UnmarshalJSON decodes a value or null.
func (n *Nullable[T]) UnmarshalJSON(b []byte) error {
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		*n = Null[T]()
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*n = Value(v)
	return nil
}
