package setupiface

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"appegress/internal/dialer"
)

func sh(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return string(out), err
}

func ps(script string) (string, error) {
	return sh("powershell", "-NoProfile", "-Command", script)
}

func currentSSID() (string, error) {
	// zh-CN 下 netsh 默认输出 GBK, 先 chcp 65001 取 UTF-8 再解析
	out, err := sh("cmd", "/c", "chcp 65001 >nul & netsh wlan show interfaces")
	if err != nil {
		return "", err
	}
	m := regexp.MustCompile(`(?m)^\s*SSID\s*[:：]\s*(.+?)\s*$`).FindStringSubmatch(out)
	if m == nil {
		return "", fmt.Errorf("no SSID found (WLAN not connected?)")
	}
	return strings.TrimSpace(m[1]), nil
}

func egressIP(client *http.Client) (string, error) {
	resp, err := client.Get("https://ip.sb")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ip.sb HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil {
		return "", err
	}
	ip := strings.TrimSpace(string(b))
	if net.ParseIP(ip) == nil {
		return "", fmt.Errorf("ip.sb 返回非 IP 内容: %q", ip)
	}
	return ip, nil
}

// Run 调跃点 -> 重连 WLAN(刷新栈选路) -> 复测双出口。需管理员。
func Run(phoneIface, wlanIface string, logger *log.Logger) error {
	ssid, err := currentSSID()
	if err != nil {
		return err
	}
	for _, script := range []string{
		fmt.Sprintf(`Set-NetIPInterface -InterfaceAlias '%s' -InterfaceMetric 500`, strings.ReplaceAll(phoneIface, "'", "''")),
		fmt.Sprintf(`Set-NetIPInterface -InterfaceAlias '%s' -InterfaceMetric 10`, strings.ReplaceAll(wlanIface, "'", "''")),
	} {
		if out, err := ps(script); err != nil {
			return fmt.Errorf("%s: %v\n%s (需管理员 PowerShell)", script, err, out)
		}
	}
	logger.Printf("metrics set: %s=500 %s=10", phoneIface, wlanIface)
	// 实测陷阱: 改跃点后栈可能仍用旧选路, 必须重连 WLAN
	if out, err := sh("netsh", "interface", "set", "interface", wlanIface, "admin=disable"); err != nil {
		return fmt.Errorf("disable wlan: %v\n%s", err, out)
	}
	time.Sleep(3 * time.Second)
	if out, err := sh("netsh", "interface", "set", "interface", wlanIface, "admin=enable"); err != nil {
		return fmt.Errorf("enable wlan: %v\n%s", err, out)
	}
	time.Sleep(5 * time.Second)
	if out, err := sh("netsh", "wlan", "connect", "name="+ssid); err != nil {
		return fmt.Errorf("wlan connect: %v\n%s", err, out)
	}
	time.Sleep(8 * time.Second)

	direct := &http.Client{Timeout: 15 * time.Second}
	viaPhone := &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{
		DialContext: (&dialer.Egress{Iface: phoneIface}).Dial,
	}}
	w, err := egressIP(direct)
	if err != nil {
		return fmt.Errorf("direct egress check: %w", err)
	}
	p, err := egressIP(viaPhone)
	if err != nil {
		return fmt.Errorf("phone egress check: %w", err)
	}
	logger.Printf("egress direct(WiFi)=%s phone=%s", w, p)
	if w == p {
		return fmt.Errorf("两条出口相同(%s): 跃点未生效或手机无网, 请检查", w)
	}
	return nil
}
