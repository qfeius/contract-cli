package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"cn.qfei/contract-cli/internal/credential"
)

func TestDeviceLoginRechecksPendingAfterProcessExit(t *testing.T) {
	for _, code := range []string{"access_denied", "expired_token", "invalid_grant"} {
		t.Run(code, func(t *testing.T) {
			store := newLockedDeviceCredentialStore()
			old := pendingCredential(credential.PendingStatusPending)
			old.Pending.PollIntervalSeconds = 1
			store.values["contract"] = old
			// Both processes exit before the user rejects the still-valid grant in the browser.
			for range 2 {
				app := newDeviceAuthStateTestApp(t, &bytes.Buffer{}, store, func(_ *http.Request) (*http.Response, error) {
					t.Fatal("short wait must not poll or replace the grant")
					return nil, errors.New("unexpected request")
				})
				if err := app.Run(context.Background(), []string{"auth", "device-login", "--timeout", "20ms"}); !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("expected timeout, got %v", err)
				}
			}
			output := &bytes.Buffer{}
			calls := 0
			started := time.Now()
			app := newDeviceAuthStateTestApp(t, output, store, func(request *http.Request) (*http.Response, error) {
				calls++
				if err := request.ParseForm(); err != nil {
					t.Fatal(err)
				}
				switch calls {
				case 1:
					if request.Form.Get("device_code") != old.Pending.DeviceCode || time.Since(started) < time.Second {
						t.Fatal("must check old grant respecting its interval")
					}
					if output.Len() != 0 {
						t.Fatal("old authorization URL emitted before verifying server state")
					}
					response := jsonResponse(`{"error":"` + code + `"}`)
					response.StatusCode = http.StatusBadRequest
					return response, nil
				case 2:
					if request.URL.Path != "/device" {
						t.Fatal("expected a fresh grant after confirmed rejection")
					}
					return jsonResponse(`{"device_code":"new-device","user_code":"new","verification_uri_complete":"https://myaccount.qfei.cn/device?user_code=new","expires_in":600,"interval":1}`), nil
				case 3:
					if request.Form.Get("device_code") != "new-device" || !strings.Contains(output.String(), "user_code=new") {
						t.Fatal("must output and exchange only the new grant")
					}
					return jsonResponse(`{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`), nil
				default:
					t.Fatal("unexpected retry")
					return nil, errors.New("unexpected request")
				}
			})
			err := app.Run(context.Background(), []string{"auth", "device-login", "--timeout", "5s"})
			stored, loadErr := store.Load("contract")
			if err != nil || loadErr != nil || calls != 3 || stored.Pending != nil || stored.Token == nil || !strings.Contains(output.String(), "Authorization: authorized") || strings.Contains(output.String(), "user_code=user-a") {
				t.Fatalf("one-click recovery failed: calls=%d error=%v load=%v output=%s", calls, err, loadErr, output)
			}
		})
	}
}

func TestDeviceLoginPendingPreflightOutcomes(t *testing.T) {
	for _, scenario := range []string{"pending-then-denied", "slow-down", "authorized", "network", "save-failed", "authorized-save-failed", "init"} {
		t.Run(scenario, func(t *testing.T) {
			store := newLockedDeviceCredentialStore()
			old := pendingCredential(credential.PendingStatusPending)
			old.Pending.PollIntervalSeconds = 1
			store.values["contract"] = old
			failing := &reconnectFailStore{lockedDeviceCredentialStore: store}
			output := &bytes.Buffer{}
			calls := 0
			app := newDeviceAuthStateTestApp(t, output, failing, func(request *http.Request) (*http.Response, error) {
				calls++
				if scenario == "init" || request.URL.Path != "/token" {
					t.Fatal("must not create a new grant")
				}
				if calls == 1 && output.Len() != 0 {
					t.Fatal("unchecked link emitted")
				}
				code := "authorization_pending"
				switch scenario {
				case "authorized", "authorized-save-failed":
					failing.failSave = scenario == "authorized-save-failed"
					return jsonResponse(`{"access_token":"private-access","refresh_token":"private-refresh","expires_in":3600}`), nil
				case "network":
					return nil, errors.New("unknown network result")
				case "save-failed":
					failing.failSave = true
					code = "access_denied"
				case "slow-down":
					code = "slow_down"
				case "pending-then-denied":
					if calls == 2 {
						if !strings.Contains(output.String(), "user_code=user-a") {
							t.Fatal("confirmed pending URL was not reused")
						}
						code = "access_denied"
					}
				}
				response := jsonResponse(`{"error":"` + code + `"}`)
				response.StatusCode = http.StatusBadRequest
				return response, nil
			})
			args := []string{"auth", "device-login", "--timeout", "3s"}
			if scenario == "init" {
				args = []string{"auth", "init"}
			}
			err := app.Run(context.Background(), args)
			stored, loadErr := store.Load("contract")
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			switch scenario {
			case "init":
				if err != nil || calls != 0 || !strings.Contains(output.String(), "user_code=user-a") {
					t.Fatalf("init changed: calls=%d error=%v output=%s", calls, err, output)
				}
			case "authorized":
				if err != nil || calls != 1 || stored.Token == nil || stored.Pending != nil || strings.Contains(output.String(), "https://") || !strings.Contains(output.String(), "Authorization: authorized") {
					t.Fatalf("authorization not recovered: calls=%d error=%v output=%s", calls, err, output)
				}
			case "pending-then-denied":
				if err == nil || calls != 2 || stored.Pending.Status != credential.PendingStatusDenied {
					t.Fatalf("current denial must stop: calls=%d error=%v", calls, err)
				}
			case "slow-down":
				if !errors.Is(err, context.DeadlineExceeded) || calls != 1 || stored.Pending.PollIntervalSeconds != 6 || !strings.Contains(output.String(), "user_code=user-a") {
					t.Fatalf("backoff not respected: calls=%d error=%v output=%s", calls, err, output)
				}
			default:
				if err == nil || calls != 1 || output.Len() != 0 || stored.Pending.DeviceCode != old.Pending.DeviceCode {
					t.Fatalf("preflight must fail closed: calls=%d error=%v output=%s", calls, err, output)
				}
			}
		})
	}
}

func TestDeviceLoginPreflightDoesNotRestartNewlyDeniedGrant(t *testing.T) {
	store := newLockedDeviceCredentialStore()
	old := pendingCredential(credential.PendingStatusPending)
	old.Pending.PollIntervalSeconds = 1
	store.values["contract"] = old
	output := &bytes.Buffer{}
	calls := 0
	app := newDeviceAuthStateTestApp(t, output, store, func(request *http.Request) (*http.Response, error) {
		calls++
		if calls == 2 && request.URL.Path == "/device" {
			return jsonResponse(`{"device_code":"new-device","user_code":"new","verification_uri_complete":"https://myaccount.qfei.cn/device?user_code=new","expires_in":600,"interval":1}`), nil
		}
		if calls > 3 || request.URL.Path != "/token" {
			t.Fatal("must replace the old grant only once")
		}
		response := jsonResponse(`{"error":"access_denied"}`)
		response.StatusCode = http.StatusBadRequest
		return response, nil
	})
	err := app.Run(context.Background(), []string{"auth", "device-login", "--timeout", "5s"})
	stored, loadErr := store.Load("contract")
	if err == nil || loadErr != nil || calls != 3 || stored.Pending.Status != credential.PendingStatusDenied || stored.Pending.DeviceCode != "new-device" || strings.Contains(output.String(), "user_code=user-a") {
		t.Fatalf("new denial must stop: calls=%d error=%v output=%s", calls, err, output)
	}
}

func TestDeviceLoginPendingPreflightResumesBackoff(t *testing.T) {
	store := newLockedDeviceCredentialStore()
	old := pendingCredential(credential.PendingStatusPending)
	old.Pending.PollIntervalSeconds = 10
	store.values["contract"] = old
	first := newDeviceAuthStateTestApp(t, &bytes.Buffer{}, store, func(_ *http.Request) (*http.Response, error) {
		t.Fatal("must not bypass long backoff")
		return nil, errors.New("unexpected request")
	})
	if err := first.Run(context.Background(), []string{"auth", "device-login", "--timeout", "20ms"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected timeout: %v", err)
	}
	stored, err := store.Load("contract")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(stored.Pending)
	if err != nil {
		t.Fatal(err)
	}
	var schedule struct {
		NextPollAt time.Time `json:"next_poll_at"`
	}
	if err := json.Unmarshal(raw, &schedule); err != nil || !schedule.NextPollAt.Equal(fixedCLINow().Add(10*time.Second)) {
		t.Fatalf("backoff must survive process exit, got %s: %v", raw, err)
	}
	// Simulate the next invocation after most of the backoff has elapsed.
	update, err := json.Marshal(map[string]time.Time{"next_poll_at": fixedCLINow().Add(100 * time.Millisecond)})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(update, stored.Pending); err != nil {
		t.Fatal(err)
	}
	if err := store.Save("contract", stored); err != nil {
		t.Fatal(err)
	}
	calls := 0
	output := &bytes.Buffer{}
	next := newDeviceAuthStateTestApp(t, output, store, func(_ *http.Request) (*http.Response, error) {
		calls++
		return jsonResponse(`{"access_token":"access","refresh_token":"refresh","expires_in":3600}`), nil
	})
	if err := next.Run(context.Background(), []string{"auth", "device-login", "--timeout", "1s"}); err != nil || calls != 1 || strings.Contains(output.String(), "https://") {
		t.Fatalf("backoff restarted instead of resumed: calls=%d error=%v output=%s", calls, err, output)
	}
}
