package cpa

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/wangxiaoshuai136/xiaoyi-oauth/internal/xiaoyi"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func jsonHTTPResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestRenewCloudCredentialTriesStoredUATBeforeRefresh(t *testing.T) {
	previous := http.DefaultTransport
	defer func() { http.DefaultTransport = previous }()

	var calls []string
	http.DefaultTransport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/user-credential/v1/business-credential/create":
			auth := req.Header.Get("Authorization")
			calls = append(calls, "create:"+auth)
			if auth == "Bearer stale" {
				return jsonHTTPResponse(http.StatusUnauthorized, `{"code":"authFailed"}`), nil
			}
			return jsonHTTPResponse(http.StatusOK, `{"credentialResult":{"businessCredential":"new-cred","validTime":1893456000}}`), nil
		case "/user-credential/v1/xiaoyiwork/refresh-token":
			calls = append(calls, "refresh")
			return jsonHTTPResponse(http.StatusOK, `{"token":"fresh"}`), nil
		default:
			t.Fatalf("unexpected request: %s", req.URL)
			return nil, nil
		}
	})

	p := NewPlugin(nil)
	auth := &requestAuth{
		Auth:           xiaoyi.Auth{BusinessCredential: "old-cred", UID: "1000", DeviceID: "device"},
		UID:            "1000",
		DeviceID:       "device",
		ClientID:       "client",
		AccessToken:    "stale",
		AccessTokenExp: time.Now().Add(-time.Hour).UnixMilli(),
		RefreshToken:   "refresh",
	}
	credential, validUntil, err := p.renewCloudCredential(context.Background(), auth)
	if err != nil {
		t.Fatalf("renewCloudCredential: %v", err)
	}
	if credential != "new-cred" || validUntil != 1893456000 || auth.AccessToken != "fresh" {
		t.Fatalf("unexpected renewal result: credential=%q validUntil=%d accessToken=%q", credential, validUntil, auth.AccessToken)
	}
	want := []string{"create:Bearer stale", "refresh", "create:Bearer fresh"}
	if strings.Join(calls, ",") != strings.Join(want, ",") {
		t.Fatalf("unexpected call order: %v", calls)
	}
}

func TestRenewCloudCredentialUsesStoredUATWhenCloudStillAcceptsIt(t *testing.T) {
	previous := http.DefaultTransport
	defer func() { http.DefaultTransport = previous }()

	createCalls := 0
	http.DefaultTransport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/user-credential/v1/business-credential/create" {
			t.Fatalf("unexpected request: %s", req.URL)
		}
		createCalls++
		return jsonHTTPResponse(http.StatusOK, `{"credentialResult":{"businessCredential":"new-cred","validTime":1893456000}}`), nil
	})

	p := NewPlugin(nil)
	auth := &requestAuth{
		Auth:           xiaoyi.Auth{BusinessCredential: "old-cred", UID: "1000", DeviceID: "device"},
		UID:            "1000",
		DeviceID:       "device",
		ClientID:       "client",
		AccessToken:    "stale",
		AccessTokenExp: time.Now().Add(-time.Hour).UnixMilli(),
		RefreshToken:   "refresh",
	}
	credential, _, err := p.renewCloudCredential(context.Background(), auth)
	if err != nil {
		t.Fatalf("renewCloudCredential: %v", err)
	}
	if credential != "new-cred" || createCalls != 1 {
		t.Fatalf("stored UAT should be used once without refresh: credential=%q calls=%d", credential, createCalls)
	}
}

func TestQuotaExhaustedFrame(t *testing.T) {
	frame := &FrameError{Code: "111110", Message: "用户权益校验失败"}
	if !frame.QuotaExhausted() {
		t.Fatal("111110 must be treated as quota exhaustion")
	}
	if !strings.Contains(frame.Error(), "积分") {
		t.Fatalf("message should mention points: %s", frame.Error())
	}
	mapped := upstreamError(frame)
	if mapped == nil || mapped.Code != "xiaoyiwork_quota_exhausted" {
		t.Fatalf("unexpected mapping: %#v", mapped)
	}
	if mapped.HTTPStatus != 402 || mapped.Retryable {
		t.Fatalf("quota errors must be 402 and non-retryable: %#v", mapped)
	}
}

func TestFrameErrorEmpty(t *testing.T) {
	empty := &FrameError{}
	if !empty.Empty() {
		t.Fatal("an empty error frame must be treated as empty")
	}
	if empty.Error() == "" {
		t.Fatal("empty frame error needs a readable message")
	}
	detailed := &FrameError{Code: "11115", Message: "server inner"}
	if detailed.Empty() {
		t.Fatal("a detailed error frame must not be treated as empty")
	}
}

func TestWithModel(t *testing.T) {
	in := []byte(`{"model":"GLM_5.3_FLASH_VE","messages":[{"role":"user","content":"x"}],"stream":true}`)
	out, err := withModel(in, "LLM_GLM5.3")
	if err != nil {
		t.Fatalf("withModel: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if doc["model"] != "LLM_GLM5.3" {
		t.Fatalf("model = %v", doc["model"])
	}
	if _, ok := doc["messages"]; !ok {
		t.Fatal("messages must be preserved")
	}
	if doc["stream"] != true {
		t.Fatal("stream must be preserved")
	}
}
