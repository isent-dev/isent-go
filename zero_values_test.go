package isent_test

// Generated from the spec: for every property of every request body, nested objects and array items included, the
// zero value ("", 0, false, [] or {}) that the schema accepts must be sendable, and an optional property must also be
// left out when the Go value is zero. A plain string with omitempty, for instance, cannot send "", so a field the API
// takes as "" needs *string or Nullable[string], and a list it takes as [] needs omitzero.

import (
	"bytes"
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"testing"
)

// zeroValueExceptions are the properties that follow their own encoding rules instead, with the reason. Each one is
// covered by its own tests.
var zeroValueExceptions = func() map[string]string {
	out := map[string]string{}
	for _, op := range []string{"emails.send", "emails.batch[]"} {
		// An empty sender or time is never valid: the email params keep plain strings, left out when empty.
		out[op+".from"] = "an empty sender is never valid"
		out[op+".scheduled_at"] = "an empty time is never valid"
	}
	// An empty content type means the same as none: the API takes the type from the filename.
	out["emails.send.attachments[].content_type"] = "empty means detect from the filename or URL"
	for prop, reason := range notModelled {
		out[prop] = reason
	}
	return out
}()

// arrayOnly are the recipient properties the spec takes as a string or an array. The SDK takes them as []string and
// always sends an array, so only their string form ("") is skipped; [] is still checked.
var arrayOnly = func() map[string]bool {
	out := map[string]bool{}
	for _, op := range []string{"emails.send", "emails.batch[]"} {
		for _, prop := range []string{"to", "cc", "bcc", "reply_to"} {
			out[op+"."+prop] = true
		}
	}
	return out
}()

// zeroValues returns the zero JSON values the schema accepts ("" for a string, [] for an array, ...), one per
// accepted type; none when the schema's constraints rule its zero value out.
func zeroValues(spec *openAPI, s *schema) []string {
	s = resolve(spec, s)
	if s == nil {
		return nil
	}
	var out []string
	for _, v := range append(append([]*schema{}, s.AnyOf...), s.OneOf...) {
		out = append(out, zeroValues(spec, v)...)
	}
	var types []string
	switch t := s.Type.(type) {
	case string:
		types = []string{t}
	case []any:
		for _, x := range t {
			types = append(types, x.(string))
		}
	}
	for _, typ := range types {
		switch typ {
		case "string":
			ok := (s.MinLength == nil || *s.MinLength == 0) && s.Format == "" &&
				(len(s.Enum) == 0 || slices.Contains(s.Enum, "")) &&
				(s.Pattern == "" || regexp.MustCompile(s.Pattern).MatchString(""))
			if ok {
				out = append(out, `""`)
			}
		case "integer", "number":
			if (s.Minimum == nil || *s.Minimum <= 0) && (s.ExclusiveMinimum == nil || *s.ExclusiveMinimum < 0) {
				out = append(out, `0`)
			}
		case "boolean":
			out = append(out, `false`)
		case "array":
			if s.MinItems == nil || *s.MinItems == 0 {
				out = append(out, `[]`)
			}
		case "object":
			if (s.MinProperties == nil || *s.MinProperties == 0) && len(s.Required) == 0 {
				out = append(out, `{}`)
			}
		}
	}
	return out
}

// objectSchemas returns the object schemas in a request body with the Go type of each: the body, the items of an
// array body, and every nested object or array of objects.
func objectSchemas(spec *openAPI, where string, s *schema, typ reflect.Type, out map[string]struct {
	s   *schema
	typ reflect.Type
}) {
	s = resolve(spec, s)
	if s == nil {
		return
	}
	if s.Items != nil {
		objectSchemas(spec, where+"[]", s.Items, typ, out)
		return
	}
	if len(s.Properties) == 0 {
		return
	}
	typ = elem(typ)
	out[where] = struct {
		s   *schema
		typ reflect.Type
	}{s, typ}
	fields := jsonFields(typ)
	for prop, ps := range s.Properties {
		if ft, ok := fields[prop]; ok {
			objectSchemas(spec, where+"."+prop, ps, ft, out)
		}
	}
}

func TestSpecZeroValuesCanBeSentAndLeftOut(t *testing.T) {
	spec := readSpec(t)
	objects := map[string]struct {
		s   *schema
		typ reflect.Type
	}{}
	for _, ops := range spec.Paths {
		for _, op := range ops {
			if op.RequestBody == nil {
				continue
			}
			typ, ok := requestTypes[op.OperationID]
			if !ok {
				continue // TestSpecRequestBodiesAreImplemented reports it
			}
			objectSchemas(spec, op.OperationID, op.RequestBody.Content["application/json"].Schema, typ, objects)
		}
	}
	names := make([]string, 0, len(objects))
	for name := range objects {
		names = append(names, name)
	}
	sort.Strings(names)

	checked := 0
	for _, name := range names {
		o := objects[name]
		empty, err := json.Marshal(reflect.New(o.typ).Interface())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var emptyFields map[string]json.RawMessage
		_ = json.Unmarshal(empty, &emptyFields)
		for prop, ps := range o.s.Properties {
			if _, ok := zeroValueExceptions[name+"."+prop]; ok {
				continue
			}
			required := slices.Contains(o.s.Required, prop)
			// Left out: an optional property is not sent from the zero Go value.
			if raw, sent := emptyFields[prop]; sent && !required {
				t.Errorf("%s.%s: sent as %s when not set; it should be left out", name, prop, raw)
			}
			// Sent: each zero value the schema accepts survives a decode and encode of the Go type.
			for _, zero := range zeroValues(spec, ps) {
				if zero == `""` && arrayOnly[name+"."+prop] {
					continue
				}
				checked++
				v := reflect.New(o.typ)
				if err := json.Unmarshal([]byte(`{"`+prop+`":`+zero+`}`), v.Interface()); err != nil {
					t.Errorf("%s.%s: cannot hold %s: %v", name, prop, zero, err)
					continue
				}
				out, err := json.Marshal(v.Interface())
				if err != nil {
					t.Errorf("%s.%s = %s: %v", name, prop, zero, err)
					continue
				}
				var fields map[string]json.RawMessage
				_ = json.Unmarshal(out, &fields)
				if got, ok := fields[prop]; !ok || !bytes.Equal(got, []byte(zero)) {
					t.Errorf("%s.%s: %s is valid but the SDK cannot send it (got %s); use a pointer, Nullable or omitzero",
						name, prop, zero, out)
				}
			}
		}
	}
	if checked < 50 {
		t.Errorf("only %d zero values checked; is the spec walk broken?", checked)
	}
}
