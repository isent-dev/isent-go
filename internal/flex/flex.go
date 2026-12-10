// Package flex decodes the API's integers, which the contract allows as a JSON number or a numeric string.
package flex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
)

// Int is an int64 that decodes from a JSON number or a numeric string, and encodes as a number.
type Int int64

// UnmarshalJSON accepts 12 and "12". null leaves the value unchanged.
func (i *Int) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if bytes.Equal(b, []byte("null")) {
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		b = []byte(s)
	}
	n, err := strconv.ParseInt(string(b), 10, 64)
	if err != nil {
		// A float such as 12.0 is still an integer.
		f, ferr := strconv.ParseFloat(string(b), 64)
		if ferr != nil || f != float64(int64(f)) {
			return fmt.Errorf("isent: %s is not an integer", b)
		}
		n = int64(f)
	}
	*i = Int(n)
	return nil
}

// NullInt is a nullable Int: nil for JSON null.
type NullInt struct{ P *int64 }

// UnmarshalJSON accepts null, a number or a numeric string.
func (n *NullInt) UnmarshalJSON(b []byte) error {
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		n.P = nil
		return nil
	}
	var i Int
	if err := i.UnmarshalJSON(b); err != nil {
		return err
	}
	v := int64(i)
	n.P = &v
	return nil
}
