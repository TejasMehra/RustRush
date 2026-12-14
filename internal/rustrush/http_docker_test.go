package rustrush

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestHTTPContainerArgsAreHardened(t *testing.T) {
	args, err := httpContainerArgs(testSpec(ContainerConfig{}), "rustrush-1234567890abcdef", true)
	if err != nil {
		t.Fatal(err)
	}
	joined := " " + strings.Join(args, " ") + " "
	for _, required := range []string{
		" --network rustrush-1234567890abcdef ", " --network-alias service ",
		" --log-driver none ", " --cap-drop ALL ", " --security-opt no-new-privileges ",
		" --read-only ", " --pull never ", " --memory 512m ", " --pids-limit 256 ",
	} {
		if !strings.Contains(joined, required) {
			t.Errorf("missing %q", required)
		}
	}
	for _, forbidden := range []string{"--publish", "--privileged", "--network host", "docker.sock", "--cap-add"} {
		if strings.Contains(joined, forbidden) {
			t.Errorf("unexpected %q", forbidden)
		}
	}
	if _, err := httpContainerArgs(testSpec(ContainerConfig{}), "host", true); err == nil {
		t.Fatal("expected invalid network name rejection")
	}
}

func TestHTTPNetworkRequiresVerifiedIsolationAndCleansUp(t *testing.T) {
	for _, tc := range []struct {
		name       string
		inspection string
		wantErr    bool
	}{
		{"isolated", `{"Driver":"bridge","Internal":true,"EnableIPv6":false,"Options":{"com.docker.network.bridge.gateway_mode_ipv4":"isolated"},"Labels":{"io.rustrush.http-session":"NAME"}}`, false},
		{"not internal", `{"Driver":"bridge","Internal":false,"Options":{"com.docker.network.bridge.gateway_mode_ipv4":"isolated"}}`, true},
		{"gateway enabled", `{"Driver":"bridge","Internal":true,"Options":{}}`, true},
		{"ipv6 enabled", `{"Driver":"bridge","Internal":true,"EnableIPv6":true,"Options":{"com.docker.network.bridge.gateway_mode_ipv4":"isolated"}}`, true},
		{"malformed", `{`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			removed := false
			engine := &containerEngine{exec: func(_ context.Context, args []string) (string, string, error) {
				switch args[1] {
				case "create":
					if !strings.Contains(strings.Join(args, " "), "gateway_mode_ipv4=isolated") {
						t.Fatal("missing isolated gateway option")
					}

					return "id", "", nil
				case "inspect":
					if strings.Contains(args[3], "index .Labels") {
						return args[len(args)-1], "", nil
					}
					return strings.ReplaceAll(tc.inspection, "NAME", args[len(args)-1]), "", nil
				case "rm":
					removed = true
					return "", "", nil
				default:
					return "", "", errors.New("unexpected command")
				}
			}}
			_, err := engine.createHTTPNetwork(context.Background())
			if (err != nil) != tc.wantErr {
				t.Fatalf("error = %v; want error %v", err, tc.wantErr)
			}
			if removed != tc.wantErr {
				t.Fatalf("cleanup = %v; want %v", removed, tc.wantErr)
			}
		})
	}
}

func TestHTTPCleanupDoesNotRemoveUnownedResources(t *testing.T) {
	var removed bool
	engine := &containerEngine{exec: func(_ context.Context, args []string) (string, string, error) {
		if args[0] == "rm" || len(args) > 1 && args[0] == "network" && args[1] == "rm" {
			removed = true
		}
		return "different-owner", "", nil
	}}
	name := "rustrush-1234567890abcdef"
	if err := engine.removeHTTPContainer(name); err == nil {
		t.Fatal("unowned container removal must fail")
	}
	if err := engine.removeHTTPNetwork(name); err == nil {
		t.Fatal("unowned network removal must fail")
	}
	if removed {
		t.Fatal("cleanup attempted to remove an unowned resource")
	}
}
