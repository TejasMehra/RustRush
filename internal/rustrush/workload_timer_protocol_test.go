package rustrush

import (
	"strings"
	"testing"
)

func TestWorkloadTimerProtocol(t *testing.T) {
	valid := `{"duration_ns":10000,"resolution_ns":1,"stdout_base64":"aGkK","stderr_base64":"","stdout_exceeded":false,"stderr_exceeded":false,"exit_code":0,"execution_error":""}`
	result, resolution, err := parseWorkloadTimer([]byte(valid))
	if err != nil || string(result.Stdout) != "hi\n" || result.DurationNS != 10000 || resolution != 1 {
		t.Fatalf("valid response failed: %+v %d %v", result, resolution, err)
	}
	for _, invalid := range []string{
		`{}`, valid + `{}`, strings.Replace(valid, `"duration_ns":10000`, `"duration_ns":0`, 1),
		strings.Replace(valid, `"duration_ns":10000`, `"duration_ns":10000,"duration_ns":2`, 1),
		strings.Replace(valid, `"aGkK"`, `"??"`, 1),
		strings.Replace(valid, `"stdout_exceeded":false`, `"stdout_exceeded":true`, 1),
		strings.Replace(valid, `"exit_code":0`, `"exit_code":2`, 1),
	} {
		if _, _, err := parseWorkloadTimer([]byte(invalid)); err == nil {
			t.Errorf("invalid response accepted: %s", invalid)
		}
	}
}
