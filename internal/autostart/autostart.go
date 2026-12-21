package autostart

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

const (
	RunKey    = `Software\Microsoft\Windows\CurrentVersion\Run`
	ValueName = "AppEgress"
)

func reg(args ...string) error {
	exe := "reg"
	if root := os.Getenv("SystemRoot"); root != "" {
		exe = filepath.Join(root, "System32", "reg.exe")
	}
	out, err := exec.Command(exe, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("reg %v: %w\n%s", args, err, out)
	}
	return nil
}

func isNotFound(err error) bool {
	var ee *exec.ExitError
	return errors.As(err, &ee) && ee.ExitCode() == 1
}

func enabledKey(key string) (bool, error) {
	err := reg("query", `HKCU\`+key, "/v", ValueName)
	if err == nil {
		return true, nil
	}
	if isNotFound(err) {
		return false, nil
	}
	return false, err
}

func enableKey(key, exe, cfg string) error {
	val := fmt.Sprintf(`"%s" tray -c "%s"`, exe, cfg)
	return reg("add", `HKCU\`+key, "/v", ValueName, "/t", "REG_SZ", "/d", val, "/f")
}

func disableKey(key string) error {
	err := reg("delete", `HKCU\`+key, "/v", ValueName, "/f")
	if isNotFound(err) {
		return nil
	}
	return err
}

func Enabled() (bool, error)       { return enabledKey(RunKey) }
func Enable(exe, cfg string) error { return enableKey(RunKey, exe, cfg) }
func Disable() error               { return disableKey(RunKey) }
