package firefox

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const UserJSName = "user.js"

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

func WriteUserJS(dir string, port int) error {
	content := fmt.Sprintf(`// AppEgress: 火狐全部流量走本地 SOCKS5 -> 手机 USB 共享网卡
// 删除本文件并重启火狐即恢复直连 (或 appegress init-firefox -remove)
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

func RemoveUserJS(dir string) error {
	err := os.Remove(filepath.Join(dir, UserJSName))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
