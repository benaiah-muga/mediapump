package ports

import (
	"net"
	"path/filepath"
	"strconv"
	"testing"
)

func TestValidate(t *testing.T) {
	for _, valid := range []string{"127.0.0.1:8787", "localhost:9000", "[::1]:8787", "127.0.0.1:0"} {
		if err := Validate(valid); err != nil {
			t.Errorf("Validate(%q) = %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "127.0.0.1", "0.0.0.0:8787", "192.168.1.5:8787", "127.0.0.1:99999", "127.0.0.1:notaport"} {
		if err := Validate(invalid); err == nil {
			t.Errorf("Validate(%q) should fail", invalid)
		}
	}
}

func TestListenFallsBackFromOccupiedPort(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	port := occupied.Addr().(*net.TCPAddr).Port
	preferred := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))

	if _, _, _, err := Listen(preferred, false); err == nil {
		t.Fatal("strict Listen should fail on an occupied port")
	}
	listener, actual, fellBack, err := Listen(preferred, true)
	if err != nil {
		t.Fatalf("automatic Listen failed: %v", err)
	}
	defer listener.Close()
	if !fellBack {
		t.Errorf("fellBack = false, want true for occupied port")
	}
	if actual == preferred {
		t.Errorf("actual address = %q, want a fallback port", actual)
	}
	if PortFromAddr(actual) == 0 {
		t.Errorf("fallback address has no port: %q", actual)
	}
}

func TestSavedPort(t *testing.T) {
	file := filepath.Join(t.TempDir(), "port")
	if _, ok := ReadSavedPort(file); ok {
		t.Error("missing port file should not report a value")
	}
	if err := WriteSavedPort(file, 8788); err != nil {
		t.Fatalf("WriteSavedPort: %v", err)
	}
	if port, ok := ReadSavedPort(file); !ok || port != 8788 {
		t.Errorf("ReadSavedPort = %d, %v", port, ok)
	}
	if err := WriteSavedPort(file, 0); err == nil {
		t.Error("port 0 should not be saved")
	}
	if err := WriteSavedPort(file, 70000); err == nil {
		t.Error("out-of-range port should not be saved")
	}
}
