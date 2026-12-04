//go:build !windows

package xiaoyi

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
)

// ReadBusinessCredential 在非 Windows 平台上提示桌面端本地凭据读取不受支持。
func ReadBusinessCredential() (BusinessCredential, error) {
	return BusinessCredential{}, fmt.Errorf("小艺Work 桌面端本地凭据读取仅支持 Windows，请使用华为账号 OAuth 登录")
}

// ReadAuthSession 在非 Windows 平台上提示桌面端本地会话读取不受支持。
func ReadAuthSession() (AuthSession, error) {
	return AuthSession{}, fmt.Errorf("小艺Work 桌面端本地会话读取仅支持 Windows，请使用华为账号 OAuth 登录")
}

// MachineID 在 macOS / Linux 上基于系统机器标识或主机名生成稳定的 SHA-256 设备 ID。
func MachineID() (string, error) {
	for _, path := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
		if raw, err := os.ReadFile(path); err == nil {
			if id := strings.ToLower(strings.TrimSpace(string(raw))); id != "" {
				sum := sha256.Sum256([]byte(id))
				return hex.EncodeToString(sum[:]), nil
			}
		}
	}
	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		return "", fmt.Errorf("无法获取本机设备标识")
	}
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(host))))
	return hex.EncodeToString(sum[:]), nil
}
