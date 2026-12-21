package firefox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultProfileDir(t *testing.T) {
	base := t.TempDir()
	os.MkdirAll(filepath.Join(base, "Profiles", "abc.default-release"), 0o755)
	os.WriteFile(filepath.Join(base, "installs.ini"), []byte("[X]\nDefault=Profiles/abc.default-release\nLocked=1\n"), 0o644)
	got, err := DefaultProfileDir(base)
	if err != nil || filepath.Base(got) != "abc.default-release" {
		t.Fatalf("got=%q err=%v", got, err)
	}
}

func TestDefaultProfileDirMissing(t *testing.T) {
	if _, err := DefaultProfileDir(t.TempDir()); err == nil {
		t.Fatal("expected error")
	}
}

func TestWriteRemoveUserJS(t *testing.T) {
	dir := t.TempDir()
	if err := WriteUserJS(dir, 1080); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, UserJSName))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`network.proxy.type", 1`, `socks_port", 1080`, `socks_remote_dns", true`, `media.peerconnection.enabled", false`, `network.http.http3.enabled", false`} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %s", want)
		}
	}
	if err := RemoveUserJS(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, UserJSName)); !os.IsNotExist(err) {
		t.Fatal("user.js should be gone")
	}
}
