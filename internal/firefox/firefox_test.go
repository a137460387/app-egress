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

const foreignJS = "user_pref(\"browser.startup.homepage\", \"https://example.com\");\n"

func TestWriteUserJSBacksUpForeign(t *testing.T) {
	dir := t.TempDir()
	userJS := filepath.Join(dir, UserJSName)
	bak := filepath.Join(dir, bakName)
	if err := os.WriteFile(userJS, []byte(foreignJS), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteUserJS(dir, 1080); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(bak)
	if err != nil || string(b) != foreignJS {
		t.Fatalf("bak=%q err=%v, want foreign content preserved", b, err)
	}
	b, err = os.ReadFile(userJS)
	if err != nil || !strings.Contains(string(b), marker) {
		t.Fatalf("user.js=%q err=%v, want tool content", b, err)
	}
	// 再次覆盖(此时 user.js 为本工具所写): 不产生新 bak, 也不覆盖既有 bak
	if err := WriteUserJS(dir, 1081); err != nil {
		t.Fatal(err)
	}
	b, err = os.ReadFile(bak)
	if err != nil || string(b) != foreignJS {
		t.Fatalf("bak must not be overwritten: %q err=%v", b, err)
	}
}

func TestRemoveRestoresBackupAndIdempotent(t *testing.T) {
	dir := t.TempDir()
	userJS := filepath.Join(dir, UserJSName)
	bak := filepath.Join(dir, bakName)
	if err := os.WriteFile(userJS, []byte(foreignJS), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteUserJS(dir, 1080); err != nil {
		t.Fatal(err)
	}
	if err := RemoveUserJS(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(userJS)
	if err != nil || string(b) != foreignJS {
		t.Fatalf("restore: user.js=%q err=%v, want foreign content", b, err)
	}
	if _, err := os.Stat(bak); !os.IsNotExist(err) {
		t.Fatal("bak should be gone after restore")
	}
	// 二次 remove: 幂等且不得破坏已还原的用户配置
	if err := RemoveUserJS(dir); err != nil {
		t.Fatal(err)
	}
	b, err = os.ReadFile(userJS)
	if err != nil || string(b) != foreignJS {
		t.Fatalf("second remove must keep restored file: %q err=%v", b, err)
	}
}

func TestWritePACAtContent(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "proxy.pac")
	if err := WritePACAt(p, 1080); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, "SOCKS5 127.0.0.1:1080; DIRECT") || !strings.Contains(s, "function FindProxyForURL(url, host)") {
		t.Fatalf("pac content: %s", s)
	}
}

func TestWritePACUserJSPrefs(t *testing.T) {
	dir := t.TempDir()
	if err := WritePACUserJS(dir, "file:///C:/Users/x/AppData/Roaming/AppEgress/proxy.pac"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, UserJSName))
	s := string(b)
	for _, want := range []string{`network.proxy.type", 2`, `network.proxy.autoconfig_url", "file:///C:/Users/x/AppData/Roaming/AppEgress/proxy.pac"`, `media.peerconnection.enabled", false`, `network.http.http3.enabled", false`} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %s", want)
		}
	}
}

func TestWritePACUserJSBacksUpForeign(t *testing.T) {
	dir := t.TempDir()
	userJS := filepath.Join(dir, UserJSName)
	bak := filepath.Join(dir, bakName)
	if err := os.WriteFile(userJS, []byte(foreignJS), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WritePACUserJS(dir, "file:///C:/tmp/proxy.pac"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(bak)
	if err != nil || string(b) != foreignJS {
		t.Fatalf("bak=%q err=%v, want foreign content preserved", b, err)
	}
	b, err = os.ReadFile(userJS)
	if err != nil || !strings.Contains(string(b), marker) {
		t.Fatalf("user.js=%q err=%v, want PAC tool content", b, err)
	}
	// 再次覆盖(此时 user.js 为本工具所写): 不覆盖既有 bak
	if err := WritePACUserJS(dir, "file:///C:/tmp/proxy2.pac"); err != nil {
		t.Fatal(err)
	}
	b, err = os.ReadFile(bak)
	if err != nil || string(b) != foreignJS {
		t.Fatalf("bak must not be overwritten: %q err=%v", b, err)
	}
}

func TestRemovePACIdempotent(t *testing.T) {
	p := filepath.Join(t.TempDir(), PACName)
	if err := WritePACAt(p, 1080); err != nil {
		t.Fatal(err)
	}
	if err := removePACAt(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("pac should be gone")
	}
	if err := removePACAt(p); err != nil {
		t.Fatal(err)
	}
}

func TestWriteOwnUserJSNoBak(t *testing.T) {
	dir := t.TempDir()
	for _, port := range []int{1080, 1081} {
		if err := WriteUserJS(dir, port); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, bakName)); !os.IsNotExist(err) {
			t.Fatal("tool-written user.js must not produce bak")
		}
	}
	if err := RemoveUserJS(dir); err != nil {
		t.Fatal(err)
	}
	if err := RemoveUserJS(dir); err != nil {
		t.Fatalf("second remove must be idempotent: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, UserJSName)); !os.IsNotExist(err) {
		t.Fatal("user.js should be gone")
	}
}
