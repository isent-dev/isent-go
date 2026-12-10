package flex

import (
	"encoding/json"
	"testing"
)

func TestInt(t *testing.T) {
	for in, want := range map[string]int64{`12`: 12, `"12"`: 12, `-3`: -3, `12.0`: 12, `"0"`: 0} {
		var got Int
		if err := json.Unmarshal([]byte(in), &got); err != nil || int64(got) != want {
			t.Errorf("%s: got %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{`"x"`, `1.5`, `true`, `""`} {
		var got Int
		if err := json.Unmarshal([]byte(in), &got); err == nil {
			t.Errorf("%s: want an error", in)
		}
	}
	got := Int(5)
	if err := json.Unmarshal([]byte(`null`), &got); err != nil || got != 5 {
		t.Errorf("null: got %d, %v", got, err)
	}
}

func TestNullInt(t *testing.T) {
	var n NullInt
	if err := json.Unmarshal([]byte(`"7"`), &n); err != nil || n.P == nil || *n.P != 7 {
		t.Fatalf("got %v, %v", n.P, err)
	}
	if err := json.Unmarshal([]byte(`null`), &n); err != nil || n.P != nil {
		t.Fatalf("got %v, %v", n.P, err)
	}
	if err := json.Unmarshal([]byte(`"x"`), &n); err == nil {
		t.Fatal("want an error")
	}
}
