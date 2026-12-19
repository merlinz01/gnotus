package difflib

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

// testdata/opcodes.json has the opcodes Python's difflib.SequenceMatcher gets for
// pairs of token sequences.
func TestOpcodesMatchPython(t *testing.T) {
	data, err := os.ReadFile("testdata/opcodes.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		A, B []string
		Ops  [][]any
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		got := Opcodes(c.A, c.B)
		if fmt.Sprint(len(got)) != fmt.Sprint(len(c.Ops)) {
			t.Fatalf("case %d: got %v, want %v", i, got, c.Ops)
		}
		for k, op := range got {
			want := fmt.Sprint(c.Ops[k])
			if fmt.Sprint([]any{op.Tag, op.I1, op.I2, op.J1, op.J2}) != want {
				t.Fatalf("case %d: got %v, want %v", i, got, c.Ops)
			}
		}
	}
}
