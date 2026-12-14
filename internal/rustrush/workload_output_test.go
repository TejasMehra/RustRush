package rustrush

import (
	"strings"
	"testing"
)

func TestWorkloadOutputKey(t *testing.T) {
	key := func(mode, value string) string {
		t.Helper()
		result, err := workloadOutputKey([]byte(value), mode)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if key("exact", "hello\n") == key("exact", "hello") {
		t.Fatal("exact comparison must preserve trailing whitespace")
	}
	if key("json", `{"a":1,"b":[true,null]}`) != key("json", `{ "b" : [true, null], "a": 1 }`) {
		t.Fatal("JSON whitespace and object order should not affect comparison")
	}
	if key("json", `{"a":1}`) == key("json", `{"a":1.0}`) {
		t.Fatal("JSON number spellings should remain distinct")
	}
	for _, invalid := range []string{
		`{"a":1,"a":2}`, `{"a":1} {}`, `{"a":`, string([]byte{0xff}), strings.Repeat("[", 102) + "0" + strings.Repeat("]", 102),
	} {
		if _, err := workloadOutputKey([]byte(invalid), "json"); err == nil {
			t.Fatalf("invalid JSON was accepted: %q", invalid)
		}
	}
	if _, err := workloadOutputKey(nil, "unknown"); err == nil {
		t.Fatal("unknown comparison mode was accepted")
	}
}
