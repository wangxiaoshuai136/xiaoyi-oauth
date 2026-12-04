//go:build windows

package xiaoyi

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"syscall"
)

const (
	keychainRoot = `Software\ClawDesktop\keychain`
	defaultValue = "ZGVmYXVsdA"
)

// ReadBusinessCredential 从 Windows 本机桌面端注册表解密 keychain/business-credential。
func ReadBusinessCredential() (BusinessCredential, error) {
	payload, err := decryptKeychainValue("business-credential")
	if err != nil {
		return BusinessCredential{}, fmt.Errorf("读取 business-credential 失败: %w", err)
	}
	var doc struct {
		Credential   string `json:"credential"`
		UID          string `json:"uid"`
		ValidTimeSec int64  `json:"validTimeSec"`
	}
	if err := json.Unmarshal([]byte(payload), &doc); err != nil {
		return BusinessCredential{}, fmt.Errorf("解析 business-credential 失败: %w", err)
	}
	if strings.TrimSpace(doc.Credential) == "" {
		return BusinessCredential{}, fmt.Errorf("business-credential 缺少 credential 字段")
	}
	return BusinessCredential{
		Credential: strings.TrimSpace(doc.Credential),
		UID:        strings.TrimSpace(doc.UID),
		ValidUntil: doc.ValidTimeSec,
	}, nil
}

// ReadAuthSession 从 Windows 本机桌面端注册表解密 keychain/auth-session。
func ReadAuthSession() (AuthSession, error) {
	payload, err := decryptKeychainValue("auth-session")
	if err != nil {
		return AuthSession{}, fmt.Errorf("读取 auth-session 失败: %w", err)
	}
	var doc struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
		IDToken      string `json:"idToken"`
		ExpiresAt    int64  `json:"expiresAt"`
	}
	if err := json.Unmarshal([]byte(payload), &doc); err != nil {
		return AuthSession{}, fmt.Errorf("解析 auth-session 失败: %w", err)
	}
	return AuthSession{
		AccessToken:  strings.TrimSpace(doc.AccessToken),
		RefreshToken: strings.TrimSpace(doc.RefreshToken),
		IDToken:      strings.TrimSpace(doc.IDToken),
		ExpiresAt:    doc.ExpiresAt,
	}, nil
}

func decryptKeychainValue(service string) (string, error) {
	raw, err := readRegistryString(keychainRoot+`\`+service, defaultValue)
	if err != nil {
		return "", err
	}
	envelope, err := decodeBase64(raw)
	if err != nil {
		return "", err
	}
	if len(envelope) < 3+12+16 || string(envelope[:3]) != "v10" {
		return "", fmt.Errorf("keychain 信封格式不受支持")
	}
	master, err := readOSCryptMasterKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(master)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	sealed := append(append([]byte(nil), envelope[15:len(envelope)-16]...), envelope[len(envelope)-16:]...)
	plain, err := gcm.Open(nil, envelope[3:15], sealed, nil)
	if err != nil {
		return "", fmt.Errorf("keychain AES-GCM 解密失败: %w", err)
	}
	var outer struct {
		V string `json:"v"`
	}
	if err := json.Unmarshal(plain, &outer); err != nil {
		return "", fmt.Errorf("keychain 明文不是预期 JSON: %w", err)
	}
	return outer.V, nil
}

// MachineID 与 Windows 上 node-machine-id 一致：读取 MachineGuid 转小写计算 SHA-256。
func MachineID() (string, error) {
	guid, err := readRegistryStringRoot(syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Microsoft\Cryptography`, "MachineGuid")
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(guid))))
	return hex.EncodeToString(sum[:]), nil
}
