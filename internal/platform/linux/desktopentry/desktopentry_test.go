package desktopentry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstall(t *testing.T) {
	home := t.TempDir()
	entry := filepath.Join(home, "applications", AppID+".desktop")
	read := func() string {
		t.Helper()
		data, err := os.ReadFile(entry)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	install := func(exe string) {
		t.Helper()
		if err := Install(home, exe, []byte("png")); err != nil {
			t.Fatal(err)
		}
	}

	install("/opt/one/wassap")
	if got := read(); !strings.Contains(got, "\nExec=\"/opt/one/wassap\"\n") {
		t.Fatalf("launcher does not start the app:\n%s", got)
	}
	icon := filepath.Join(home, "icons", "hicolor", "512x512", "apps", AppID+".png")
	if data, err := os.ReadFile(icon); err != nil || string(data) != "png" {
		t.Errorf("icon = %q, %v", data, err)
	}

	edited := read() + "X-Mine=yes\n"
	if err := os.WriteFile(entry, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	install("/opt/one/wassap")
	if read() != edited {
		t.Error("an edited launcher for the same executable was replaced")
	}

	install("/opt/two/wassap")
	if got := read(); !strings.Contains(got, "\nExec=\"/opt/two/wassap\"\n") {
		t.Errorf("launcher still starts the old location:\n%s", got)
	}
}

func TestExecLineEscaping(t *testing.T) {
	if got, want := escape(quote(`/a b/100%/$x\y"`)), `"/a b/100%%/\\$x\\\\y\\""`; got != want {
		t.Errorf("Exec = %s, want %s", got, want)
	}
}
