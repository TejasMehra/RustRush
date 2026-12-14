package rustrush

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestHTTPDockerIsolation(t *testing.T) {
	if os.Getenv("RUSTRUSH_HTTP_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_HTTP_DOCKER_TESTS=1 for the real Docker isolation probe")
	}
	skipIfRoot(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := localDockerEndpoint(ctx, docker, 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := newContainerEngine(ctx, ContainerConfig{}, nil, localDockerExec(docker, endpoint))
	if err != nil {
		t.Fatal(err)
	}
	engine.localHost = endpoint
	hostListener, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer hostListener.Close()
	hostPort := fmt.Sprint(hostListener.Addr().(*net.TCPAddr).Port)
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	var hostAddresses []string
	for _, address := range addresses {
		ip, _, err := net.ParseCIDR(address.String())
		if err == nil && ip.To4() != nil && !ip.IsLoopback() && !ip.IsUnspecified() {
			hostAddresses = append(hostAddresses, ip.String())
		}
	}
	if len(hostAddresses) == 0 || len(hostAddresses) > 16 {
		t.Fatal("cannot establish a bounded set of host IPv4 addresses for the isolation probe")
	}
	newNetwork := func() string {
		network, err := engine.createHTTPNetwork(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := engine.removeHTTPNetwork(network); err != nil {
				t.Error(err)
			}
		})
		return network
	}
	first, second := newNetwork(), newNetwork()
	dir, out := t.TempDir(), t.TempDir()
	side := HTTPSide{Image: "python:3", Run: []string{"python3", "-m", "http.server", "8080", "--bind", "0.0.0.0"}}
	type networkInfo struct {
		Containers map[string]struct {
			Name        string `json:"Name"`
			IPv4Address string `json:"IPv4Address"`
		} `json:"Containers"`
		IPAM struct {
			Config []struct {
				Gateway string `json:"Gateway"`
				Subnet  string `json:"Subnet"`
			} `json:"Config"`
		} `json:"IPAM"`
	}
	inspect := func(network string) networkInfo {
		t.Helper()
		out, stderr, err := engine.exec(ctx, []string{"network", "inspect", "--format", "{{json .}}", network})
		if err != nil {
			t.Fatalf("inspect network: %s %v", stderr, err)
		}
		var info networkInfo
		if err := json.Unmarshal([]byte(out), &info); err != nil {
			t.Fatal(err)
		}
		return info
	}
	err = withHTTPService(ctx, engine, first, dir, out, side, func(_ string) error {
		firstInfo := inspect(first)
		if len(firstInfo.Containers) != 1 || len(firstInfo.IPAM.Config) == 0 {
			return fmt.Errorf("unexpected first network setup")
		}
		gateway := firstInfo.IPAM.Config[0].Gateway
		if gateway == "" {
			ip, _, err := net.ParseCIDR(firstInfo.IPAM.Config[0].Subnet)
			if err != nil || ip.To4() == nil {
				return fmt.Errorf("isolated network has no usable IPv4 subnet")
			}
			ip = ip.To4()
			ip[3]++
			gateway = ip.String()
		}
		for _, container := range firstInfo.Containers {
			settings, stderr, err := engine.exec(ctx, []string{"inspect", "--format", "{{json .HostConfig}}", container.Name})
			if err != nil {
				return fmt.Errorf("inspect service settings: %s", firstLine(stderr, err))
			}
			var config struct {
				Privileged     bool
				ReadonlyRootfs bool
				PortBindings   map[string]any
				CapDrop        []string
				NetworkMode    string
			}
			if err := json.Unmarshal([]byte(settings), &config); err != nil {
				return err
			}
			if config.Privileged || !config.ReadonlyRootfs || len(config.PortBindings) != 0 ||
				len(config.CapDrop) != 1 || config.CapDrop[0] != "ALL" || config.NetworkMode != first {
				return fmt.Errorf("service container does not use required isolation")
			}
		}
		return withHTTPService(ctx, engine, second, dir, out, side, func(_ string) error {
			other := inspect(second)
			if len(other.Containers) != 1 {
				return fmt.Errorf("unexpected second network setup")
			}
			var otherIP string
			for _, container := range other.Containers {
				otherIP = strings.Split(container.IPv4Address, "/")[0]
			}
			program := `import socket, sys, time
def blocked(host, port):
    s = socket.socket(); s.settimeout(1)
    try: return s.connect_ex((host, port)) != 0
    finally: s.close()
for _ in range(50):
    try:
        s = socket.create_connection(("service", 8080), timeout=1)
        s.sendall(b"GET / HTTP/1.0\r\nHost: service\r\n\r\n")
        response = s.recv(64); s.close()
        if not response.startswith(b"HTTP/1.0 200"): sys.exit(2)
        break
    except OSError: time.sleep(.1)
else: sys.exit(3)
hostport = int(sys.argv[3])
for host, port in [(sys.argv[1], 8080), (sys.argv[2], hostport), ("1.1.1.1", 80)] + [(h, hostport) for h in sys.argv[4:]]:
    if not blocked(host, port): sys.exit(4)
try:
    hosts = socket.getaddrinfo("host.docker.internal", hostport, socket.AF_INET)
except OSError:
    hosts = []
for host in hosts:
    if not blocked(host[4][0], hostport): sys.exit(5)
print("service reachable; host listener, unrelated network and external address blocked")`
			name, err := newContainerName()
			if err != nil {
				return err
			}
			args, err := httpContainerArgs(containerSpec{
				Name: name, Image: "python:3", User: engine.user, Config: engine.config, Workdir: "/tmp",
				Command: append([]string{"python3", "-c", program, otherIP, gateway, hostPort}, hostAddresses...),
			}, first, false)
			if err != nil {
				return err
			}
			output, stderr, err := engine.exec(ctx, args)
			if err != nil {
				return errorsWithCleanup(engine, name, fmt.Errorf("isolation probe failed: %s", firstLine(stderr, err)))
			}
			t.Log(strings.TrimSpace(output))
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(inspect(first).Containers) != 0 || len(inspect(second).Containers) != 0 {
		t.Fatal("HTTP service containers were not cleaned up")
	}
}

func errorsWithCleanup(engine *containerEngine, name string, original error) error {
	if err := engine.removeHTTPContainer(name); err != nil {
		return fmt.Errorf("%v; cleanup: %w", original, err)
	}
	return original
}
