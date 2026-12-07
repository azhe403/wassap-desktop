package config

import (
	"path/filepath"
	"testing"
)

func TestHTTPPortDefault(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "config.json"))
	port, err := s.GetHTTPPort()
	if err != nil {
		t.Fatal(err)
	}
	if port != DefaultHTTPPort {
		t.Fatalf("want default %d, got %d", DefaultHTTPPort, port)
	}
}

func TestHTTPPortRoundTrip(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err := s.SetHTTPPort(4321); err != nil {
		t.Fatal(err)
	}
	port, err := s.GetHTTPPort()
	if err != nil {
		t.Fatal(err)
	}
	if port != 4321 {
		t.Fatalf("want 4321, got %d", port)
	}
}

func TestHTTPPortRejectsInvalid(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "config.json"))
	for _, bad := range []int{0, -1, 65536} {
		if err := s.SetHTTPPort(bad); err == nil {
			t.Fatalf("port %d: want error", bad)
		}
	}
}
