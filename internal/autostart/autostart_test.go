package autostart

import "testing"

const testKey = `Software\AppEgressTest`

func TestEnableDisableRoundTrip(t *testing.T) {
	defer disableKey(testKey)
	if err := enableKey(testKey, `C:\x\appegress.exe`, `C:\x\config.yaml`); err != nil {
		t.Fatal(err)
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
