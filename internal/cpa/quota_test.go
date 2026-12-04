package cpa

import (
	"strings"
	"testing"
	"time"
)

func TestBuildQuotaResponseMonthlyWindowAndNoDuplicateSummary(t *testing.T) {
	body := []byte(`{
		"celiaPremiumPrivilege": {
			"aiPoints": {
				"totalPoints": 66.36,
				"freePoints": 66.36,
				"giftPoints": 0,
				"purchasedPoints": 0,
				"memberPoints": 0,
				"compstPoints": 0
			},
			"membership": {
				"skuGroupId": "xy_free_benefit",
				"skuGroupName": "小艺体验版"
			},
			"subscription": {
				"skuName": "华为账号"
			}
		}
	}`)
	got := buildQuotaResponse(body)
	if got.Subscription == nil || got.Subscription.Plan != "小艺体验版" {
		t.Fatalf("unexpected subscription: %+v", got.Subscription)
	}
	if len(got.Summary) != 0 {
		t.Fatalf("expected no duplicate summary rows, got %+v", got.Summary)
	}
	if len(got.Groups) != 1 || got.Groups[0].DisplayName != "" || len(got.Groups[0].Buckets) != 1 {
		t.Fatalf("unexpected groups: %+v", got.Groups)
	}
	bucket := got.Groups[0].Buckets[0]
	if bucket.Window != "月度免费额度" {
		t.Fatalf("window = %q, want 月度免费额度", bucket.Window)
	}
	if bucket.ResetTime == "" {
		t.Fatal("expected RFC3339 resetTime")
	}
	if _, err := time.Parse(time.RFC3339, bucket.ResetTime); err != nil {
		t.Fatalf("invalid resetTime %q: %v", bucket.ResetTime, err)
	}
	if !strings.Contains(bucket.Description, "剩余 66.36 / 200 积分") {
		t.Fatalf("unexpected description: %q", bucket.Description)
	}
}
