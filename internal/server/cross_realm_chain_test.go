package server

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/ratelimit"
)

// TestCrossRealmChainTargetSwitchesRealm：降级链目标带域前缀（global:m1）时，
// 要切到 global 域选号，且出站 body 只写裸名（上游只认裸名）。
func TestCrossRealmChainTargetSwitchesRealm(t *testing.T) {
	up := &switchUpstream{replies: []struct {
		status int
		body   string
	}{{429, rateLimit6004Body}, {200, okChatSSE}}}
	tr := ratelimit.NewTracker(ratelimit.TrackerConfig{
		Path: filepath.Join(t.TempDir(), "limits.json"),
		Deps: ratelimit.Deps{
			Now:    time.Now,
			Realms: func() []string { return []string{"cn", "global"} },
			Models: func(string) []string { return []string{"m1", "m2"} },
			Rates:  func(string) map[string]string { return map[string]string{"m1": "1", "m2": "2"} },
			Accounts: func() []ratelimit.Account {
				return []ratelimit.Account{{UID: "u1", Realm: "cn"}, {UID: "u2", Realm: "global"}}
			},
			Usage: func(time.Duration) []ratelimit.UsageRow { return nil },
		},
	})
	if _, err := tr.Save(ratelimit.Policy{
		Default:   ratelimit.Normalize(ratelimit.ModelLimit{Source: ratelimit.SourceManual, ChainMode: ratelimit.ChainOff}),
		Overrides: []ratelimit.ModelLimit{{Realm: "cn", Model: "m1", Chain: []string{"global:m1", "cn:m2"}}},
	}); err != nil {
		t.Fatal(err)
	}
	u1 := &auth.Auth{UID: "u1", AccessToken: "at-u1", ExpiresAt: 9999999999}
	u2 := &auth.Auth{UID: "u2", AccessToken: "at-u2", ExpiresAt: 9999999999}
	if _, err := auth.BackfillRealmFor(u2, "global"); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(Config{Pool: testPoolWith(u1, u2), Upstream: up.client(), MaxRotate: 3, ModelLimits: tr})
	rec := doFallbackChat(h, "m1")
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
	up.mu.Lock()
	defer up.mu.Unlock()
	if len(up.calls) != 2 {
		t.Fatalf("应两次调用（cn 6004 → global 重试），得到 %+v", up.calls)
	}
	if up.calls[1].model != "m1" {
		t.Fatalf("出站 body 只写裸名，得到 %q", up.calls[1].model)
	}
	if up.calls[1].auth != "Bearer at-u2" {
		t.Fatalf("应切到 global 账号 u2，得到 %q", up.calls[1].auth)
	}
}
