package xiaoyi

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	// CloudBaseURL 是小艺云端模型推理接口根地址。
	CloudBaseURL = "https://hag-drcn.op.dbankcloud.com/celia/v1/sse-api"
	// BusinessID 是小艺请求头携带的业务标识。
	BusinessID = "WINPC_XIAOYI_WORK"

	credentialCreateURL = "https://hag-drcn.op.dbankcloud.com/user-credential/v1/business-credential/create"
	refreshTokenURL     = "https://hag-drcn.op.dbankcloud.com/user-credential/v1/xiaoyiwork/refresh-token"
	privilegeQueryURL   = "https://hag-drcn.op.dbankcloud.com/ability-billing/v1/agent-purchases-client/privilege/query"
)

// BusinessCredential 表示小艺云端业务访问凭据。
type BusinessCredential struct {
	Credential string
	UID        string
	ValidUntil int64
}

// AuthSession 表示华为账号登录会话令牌组。
type AuthSession struct {
	AccessToken  string
	RefreshToken string
	IDToken      string
	ExpiresAt    int64
}

// DeviceID 生成与账号绑定的稳定设备标识 "[machineId]_[uid]"。
func DeviceID(uid string) (string, error) {
	machine, err := MachineID()
	if err != nil || strings.TrimSpace(machine) == "" {
		host, _ := os.Hostname()
		if strings.TrimSpace(host) == "" {
			host = "xiaoyi-oauth"
		}
		sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(host))))
		machine = hex.EncodeToString(sum[:])
	}
	if strings.TrimSpace(uid) == "" {
		return machine, nil
	}
	return machine + "_" + strings.TrimSpace(uid), nil
}

// DisplayName 从华为 id_token 中提取可读昵称。
func DisplayName(idToken string) string {
	parts := strings.Split(idToken, ".")
	if len(parts) < 2 {
		return ""
	}
	payload := strings.NewReplacer("-", "+", "_", "/").Replace(parts[1])
	for len(payload)%4 != 0 {
		payload += "="
	}
	raw, err := decodeBase64(payload)
	if err != nil {
		return ""
	}
	var claims struct {
		GivenName   string `json:"given_name"`
		DisplayName string `json:"display_name"`
		Nickname    string `json:"nickname"`
	}
	if json.Unmarshal(raw, &claims) != nil {
		return ""
	}
	for _, name := range []string{claims.GivenName, claims.Nickname, claims.DisplayName} {
		if strings.TrimSpace(name) != "" {
			return strings.TrimSpace(name)
		}
	}
	return ""
}

// ClientID 从华为 id_token 中读取客户端应用 ID（aud）。
func ClientID(idToken string) string {
	parts := strings.Split(idToken, ".")
	if len(parts) < 2 {
		return ""
	}
	payload := strings.NewReplacer("-", "+", "_", "/").Replace(parts[1])
	for len(payload)%4 != 0 {
		payload += "="
	}
	raw, err := decodeBase64(payload)
	if err != nil {
		return ""
	}
	var claims struct {
		Aud string `json:"aud"`
	}
	if json.Unmarshal(raw, &claims) != nil {
		return ""
	}
	return strings.TrimSpace(claims.Aud)
}

// RefreshAccessToken 使用已保存的 refreshToken 换取新的 UAT。
func RefreshAccessToken(ctx context.Context, cred, uid, deviceID, refreshToken string) (string, error) {
	body, _ := json.Marshal(map[string]string{"refreshToken": refreshToken})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, refreshTokenURL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("businessCredential", cred)
	req.Header.Set("x-uid", uid)
	req.Header.Set("x-device-id", deviceID)
	req.Header.Set("x-hag-trace-id", randomHex(16))
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("刷新 access token 失败 HTTP %d: %s", resp.StatusCode, truncateText(string(raw), 200))
	}
	var doc struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || strings.TrimSpace(doc.Token) == "" {
		return "", fmt.Errorf("刷新 access token 响应缺少 token")
	}
	return strings.TrimSpace(doc.Token), nil
}

// CreateBusinessCredential 使用华为 UAT 签发新的小艺云端业务凭据。
func CreateBusinessCredential(ctx context.Context, accessToken, uid, deviceID, clientID string) (string, int64, error) {
	now := time.Now().UnixMilli()
	body, _ := json.Marshal(map[string]string{
		"deviceId": deviceID,
		"uid":      uid,
		"clientId": clientID,
		"sysVer":   "5.0.0",
		"version":  "1.0.0",
		"ts":       fmt.Sprintf("%d", now),
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, credentialCreateURL, bytes.NewReader(body))
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("x-uid", uid)
	req.Header.Set("x-client-version", "1.0.0")
	req.Header.Set("x-hag-trace-id", randomHex(16))
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", 0, fmt.Errorf("创建 business credential 失败 HTTP %d: %s", resp.StatusCode, truncateText(string(raw), 200))
	}
	var doc struct {
		Code             string `json:"code"`
		CredentialResult struct {
			BusinessCredential string `json:"businessCredential"`
			Credential         string `json:"credential"`
			ValidTime          int64  `json:"validTime"`
		} `json:"credentialResult"`
		Data struct {
			BusinessCredential string `json:"businessCredential"`
			Credential         string `json:"credential"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", 0, fmt.Errorf("创建 business credential 响应非 JSON")
	}
	cred := firstNonEmpty(doc.CredentialResult.BusinessCredential, doc.CredentialResult.Credential, doc.Data.BusinessCredential, doc.Data.Credential)
	if cred == "" {
		return "", 0, fmt.Errorf("创建 business credential 响应缺少 credential")
	}
	return cred, doc.CredentialResult.ValidTime, nil
}

// QueryPrivilege 查询账号积分与套餐权益原始载荷。
func QueryPrivilege(ctx context.Context, credential, uid, deviceID string) ([]byte, error) {
	body, _ := json.Marshal(map[string]any{
		"accountType": "HW_UID",
		"agentId":     "1",
		"endpoint": map[string]any{
			"device": map[string]any{
				"brand":      "HUAWEI",
				"deviceId":   deviceID,
				"deviceType": "11",
				"prdVer":     "1.0.7.7",
			},
			"eduMode":           "NONEDU",
			"foregroundPkgName": "",
			"isXiaoyiAPP":       false,
			"language":          "zh_CN",
			"languageMode":      "MANDARIN",
			"locale":            "default",
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, privilegeQueryURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("businessCredential", credential)
	req.Header.Set("x-uid", uid)
	req.Header.Set("x-device-id", deviceID)
	req.Header.Set("x-hag-trace-id", randomHex(16))
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("积分查询失败 HTTP %d: %s", resp.StatusCode, truncateText(string(raw), 200))
	}
	return raw, nil
}

func decodeBase64(text string) ([]byte, error) {
	text = strings.TrimSpace(text)
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	var lastErr error
	for _, enc := range encodings {
		if raw, err := enc.DecodeString(text); err == nil {
			return raw, nil
		} else {
			lastErr = err
		}
	}
	return nil, lastErr
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
