package autostart

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

const testKey = `Software\AppEgressTest`

func TestEnableDisableRoundTrip(t *testing.T) {
	// Defers run LIFO: register key-level cleanup first so it runs AFTER the
	// value-level cleanup, leaving no empty test key behind after the run.
	defer reg("delete", `HKCU\`+testKey, "/f") // ignore error: best-effort key removal
	defer disableKey(testKey)

	const exe = `C:\Program Files\appegress\appegress.exe`
	const cfg = `C:\my configs\config.yaml`
	if err := enableKey(testKey, exe, cfg); err != nil {
		t.Fatal(err)
	}

	// Read the stored value back and assert the full quoted command line
	// survives paths that contain spaces.
	out, err := exec.Command("reg", "query", `HKCU\`+testKey, "/v", ValueName).CombinedOutput()
	if err != nil {
		t.Fatalf("reg query: %v\n%s", err, out)
	}
	want := fmt.Sprintf(`"%s" tray -c "%s"`, exe, cfg)
	if !strings.Contains(string(out), want) {
		t.Fatalf("stored value missing quoted command line\nwant substring: %s\ngot:\n%s", want, out)
	}

	on, err := enabledKey(testKey)
	if err != nil || !on {
		t.Fatalf("on=%v err=%v", on, err)
	}
	if err := disableKey(testKey); err != nil {
		t.Fatal(err)
	}
	on, err = enabledKey(testKey)
	if err != nil || on {
		t.Fatalf("after disable on=%v err=%v", on, err)
	}
}

func TestDisableIdempotent(t *testing.T) {
	if err := disableKey(testKey); err != nil {
		t.Fatal(err)
	}
	if err := disableKey(testKey); err != nil {
		t.Fatal(err)
	}
}
