package rustrush

import "testing"

func TestLocalDockerEndpoint(t *testing.T) {
	for _, test := range []struct {
		value string
		local bool
	}{
		{"unix:///var/run/docker.sock", true},
		{"npipe:////./pipe/dockerDesktopLinuxEngine", true},
		{"tcp://example.com:2375", false},
		{"ssh://remote", false},
		{"npipe:////remote/pipe/docker_engine", false},
		{"unix:///tmp/socket\nssh://remote", false},
	} {
		if got := isLocalDockerEndpoint(test.value); got != test.local {
			t.Errorf("endpoint %q: got %v, want %v", test.value, got, test.local)
		}
	}
}
