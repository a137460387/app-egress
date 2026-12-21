package firefox

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const UserJSName = "user.js"

const (
	bakName = UserJSName + ".appegress-bak"
	marker  = "// AppEgress:" // 本工具所写 user.js 的首行标记
)

// DefaultProfileDir 读 installs.ini 的 Default=Profiles/xxx (base 为 %APPDATA%\Mozilla\Firefox)
func DefaultProfileDir(base string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(base, "installs.ini"))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Default=Profiles/") {
			return filepath.Join(base, filepath.FromSlash(strings.TrimPrefix(line, "Default="))), nil
		}
	}
	return "", fmt.Errorf("no Default=Profiles/ entry in installs.ini")
}

// protectForeignUserJS 保护用户外来配置: user.js 存在且非本工具所写时先备份为 bak;
// bak 已存在则不覆盖 bak。不存在或本工具所写则无操作。
func protectForeignUserJS(dir string) error {
	userJS := filepath.Join(dir, UserJSName)
	old, err := os.ReadFile(userJS)
	switch {
	case err == nil && !strings.Contains(string(old), marker):
		bak := filepath.Join(dir, bakName)
		if _, statErr := os.Stat(bak); os.IsNotExist(statErr) {
			if err := os.WriteFile(bak, old, 0o644); err != nil {
				return err
			}
		} else if statErr != nil {
			return statErr
		}
	case err != nil && !os.IsNotExist(err):
		return err
	}
	return nil
}

func WriteUserJS(dir string, port int) error {
	if err := protectForeignUserJS(dir); err != nil {
		return err
	}
	content := fmt.Sprintf(`// AppEgress: 火狐全部流量走本地 SOCKS5 -> 手机 USB 共享网卡
// 恢复直连: appegress init-firefox -remove 后重启火狐 (仅删本文件不回滚已写入的 prefs)
user_pref("network.proxy.type", 1);
user_pref("network.proxy.socks", "127.0.0.1");
user_pref("network.proxy.socks_port", %d);
user_pref("network.proxy.socks_version", 5);
user_pref("network.proxy.socks_remote_dns", true);
user_pref("media.peerconnection.enabled", false);
user_pref("network.http.http3.enabled", false);
`, port)
	return os.WriteFile(filepath.Join(dir, UserJSName), []byte(content), 0o644)
}

const PACName = "proxy.pac"

func PACPath() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "AppEgress", PACName), nil
}

func WritePACAt(path string, port int) error {
	content := fmt.Sprintf("function FindProxyForURL(url, host) {\n  return \"SOCKS5 127.0.0.1:%d; DIRECT\";\n}\n", port)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func WritePACUserJS(dir, pacURL string) error {
	if err := protectForeignUserJS(dir); err != nil {
		return err
	}
	content := fmt.Sprintf(`// AppEgress: PAC fail-open (代理不可达时直连, 会暴露 WiFi IP)
// 恢复直连: appegress init-firefox -remove 后重启火狐 (仅删本文件不回滚已写入的 prefs)
user_pref("network.proxy.type", 2);
user_pref("network.proxy.autoconfig_url", "%s");
user_pref("media.peerconnection.enabled", false);
user_pref("network.http.http3.enabled", false);
`, pacURL)
	return os.WriteFile(filepath.Join(dir, UserJSName), []byte(content), 0o644)
}

func removePACAt(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func RemovePAC() error {
	p, err := PACPath()
	if err != nil {
		return err
	}
	return removePACAt(p)
}

func RemoveUserJS(dir string) error {
	userJS := filepath.Join(dir, UserJSName)
	b, err := os.ReadFile(userJS)
	if os.IsNotExist(err) {
		return nil // 幂等
	}
	if err != nil {
		return err
	}
	if !strings.Contains(string(b), marker) {
		return nil // 非本工具所写, 不动用户配置 (重复 -remove 幂等)
	}
	if err := os.Remove(userJS); err != nil && !os.IsNotExist(err) {
		return err
	}
	bak := filepath.Join(dir, bakName)
	if _, err := os.Stat(bak); err == nil {
		return os.Rename(bak, userJS) // 还原用户既有配置, bak 随之消失
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}
