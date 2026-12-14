package rustrush

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// HTTP containers use a dedicated internal bridge without a host-side gateway.
// Docker versions that cannot provide this mode must fail closed.
func (engine *containerEngine) createHTTPNetwork(ctx context.Context) (string, error) {
	name, err := newContainerName()
	if err != nil {
		return "", err
	}
	_, stderr, err := engine.exec(ctx, []string{
		"network", "create", "--internal", "--driver", "bridge", "--ipv6=false",
		"--opt", "com.docker.network.bridge.gateway_mode_ipv4=isolated",
		"--label", "io.rustrush.http-session=" + name, name,
	})
	if err != nil {
		cleanupErr := engine.removeHTTPNetwork(name)
		return "", errors.Join(fmt.Errorf("create isolated HTTP network: %s; Docker must support isolated internal bridge networks", firstLine(stderr, err)), cleanupErr)
	}
	raw, stderr, err := engine.exec(ctx, []string{"network", "inspect", "--format", "{{json .}}", name})
	if err == nil {
		var network struct {
			Driver     string            `json:"Driver"`
			Internal   bool              `json:"Internal"`
			EnableIPv6 bool              `json:"EnableIPv6"`
			Options    map[string]string `json:"Options"`
			Labels     map[string]string `json:"Labels"`
		}
		err = json.Unmarshal([]byte(raw), &network)
		if err == nil && (network.Driver != "bridge" || !network.Internal || network.EnableIPv6 ||
			network.Options["com.docker.network.bridge.gateway_mode_ipv4"] != "isolated" ||
			network.Labels["io.rustrush.http-session"] != name) {
			err = errors.New("Docker did not apply the required isolated internal bridge configuration")
		}
	}
	if err != nil {
		cleanupErr := engine.removeHTTPNetwork(name)
		return "", errors.Join(fmt.Errorf("verify HTTP network isolation: %s", firstLine(stderr, err)), cleanupErr)
	}
	return name, nil
}

func (engine *containerEngine) removeHTTPNetwork(name string) error {
	if !namePattern.MatchString(name) {
		return errors.New("refusing to remove an invalid HTTP network name")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	label, stderr, err := engine.exec(ctx, []string{"network", "inspect", "--format", `{{index .Labels "io.rustrush.http-session"}}`, name})
	if err != nil {
		if strings.Contains(stderr, "No such network") {
			return nil
		}
		return fmt.Errorf("verify HTTP network ownership %s: %s", name, firstLine(stderr, err))
	}
	if strings.TrimSpace(label) != name {
		return fmt.Errorf("refusing to remove HTTP network %s without its session label", name)
	}
	_, stderr, err = engine.exec(ctx, []string{"network", "rm", name})
	if err != nil && !strings.Contains(stderr, "No such network") {
		return fmt.Errorf("remove HTTP network %s: %s", name, firstLine(stderr, err))
	}
	return nil
}

func (engine *containerEngine) removeHTTPContainer(name string) error {
	if !namePattern.MatchString(name) {
		return errors.New("refusing to remove an invalid HTTP container name")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	label, stderr, err := engine.exec(ctx, []string{"inspect", "--format", `{{index .Config.Labels "io.rustrush.http-session"}}`, name})
	if err != nil {
		if strings.Contains(stderr, "No such container") || strings.Contains(stderr, "No such object") {
			return nil
		}
		return fmt.Errorf("verify HTTP container ownership %s: %s", name, firstLine(stderr, err))
	}
	if strings.TrimSpace(label) != name {
		return fmt.Errorf("refusing to remove HTTP container %s without its session label", name)
	}
	_, stderr, err = engine.exec(ctx, []string{"rm", "--force", name})
	if err != nil && !strings.Contains(stderr, "No such container") {
		return fmt.Errorf("remove HTTP container %s: %s", name, firstLine(stderr, err))
	}
	return nil
}

// httpContainerArgs derives from the existing hardened workload configuration;
// only networking and Docker log storage differ from networkless runs.
func httpContainerArgs(spec containerSpec, network string, service bool) ([]string, error) {
	if !namePattern.MatchString(network) {
		return nil, errors.New("invalid isolated HTTP network name")
	}
	args, err := containerArgs(spec)
	if err != nil {
		return nil, err
	}
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--network" && args[i+1] == "none" {
			args[i+1] = network
			extra := []string{"--log-driver", "none", "--label", "io.rustrush.http-session=" + spec.Name}
			if service {
				extra = append(extra, "--network-alias", "service")
			}
			args = append(args[:i], append(extra, args[i:]...)...)
			return args, nil
		}
	}
	return nil, errors.New("hardened container arguments have no network option")
}
