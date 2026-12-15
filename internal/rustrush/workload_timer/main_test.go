package main

import (
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func TestReadyHandshake(t *testing.T) {
	if os.Getenv("RUSTRUSH_TIMER_TEST_HELPER") != "" {
		ready := os.NewFile(3, "ready")
		start := os.NewFile(4, "start")
		if os.Getenv("RUSTRUSH_TIMER_TEST_HELPER") == "invalid" {
			_, _ = ready.Write([]byte("X"))
			os.Exit(0)
		}
		if _, err := ready.Write([]byte("R")); err != nil {
			os.Exit(2)
		}
		var signal [1]byte
		if _, err := io.ReadFull(start, signal[:]); err != nil || signal[0] != 'S' {
			os.Exit(3)
		}
		os.Exit(0)
	}
	if runtime.GOOS == "windows" {
		t.Skip("readiness descriptors are used only inside Linux containers")
	}
	for _, mode := range []string{"valid", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			command := exec.Command(os.Args[0], "-test.run=^TestReadyHandshake$")
			command.Env = append(os.Environ(), "RUSTRUSH_TIMER_TEST_HELPER="+mode)
			duration, err := runReady(command)
			if mode == "valid" && (err != nil || duration <= 0) {
				t.Fatalf("valid handshake: duration %v, error %v", duration, err)
			}
			if mode == "invalid" && (err == nil || !strings.Contains(err.Error(), "invalid signal")) {
				t.Fatalf("invalid handshake: %v", err)
			}
		})
	}
}
