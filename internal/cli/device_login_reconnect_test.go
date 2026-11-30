package cli_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"cn.qfei/contract-cli/internal/config"
	"cn.qfei/contract-cli/internal/credential"
)

func TestDeviceLoginRecoversExpiredPendingWithoutChangingInit(t *testing.T) {
	for _, command := range []string{"init", "device-login"} {
		t.Run(command, func(t *testing.T) {
			credentials := newLockedDeviceCredentialStore()
			old := pendingCredential(credential.PendingStatusPending)
			old.Pending.ExpiresAt = fixedCLINow().Add(-time.Second)
			credentials.values["contract"] = old
			output := &bytes.Buffer{}
			calls := 0
			app := newDeviceAuthStateTestApp(t, output, credentials, func(request *http.Request) (*http.Response, error) {
				calls++
				if command == "init" || request.URL.Path != "/device" {
					t.Fatal("unexpected authorization request")
				}
				return jsonResponse(`{"device_code":"new-device","user_code":"new","verification_uri_complete":"https://myaccount.qfei.cn/device?user_code=new","expires_in":600,"interval":5}`), nil
			})
			args := []string{"auth", command}
			if command == "device-login" {
				args = append(args, "--timeout", "100ms")
			}
			err := app.Run(context.Background(), args)
			if command == "init" {
				if err != nil || calls != 0 || decodeJSONObject(t, output.Bytes())["status"] != "expired" {
					t.Fatalf("init behavior changed: calls=%d error=%v", calls, err)
				}
			} else if !errors.Is(err, context.DeadlineExceeded) || calls != 1 || !strings.Contains(output.String(), "user_code=new") {
				t.Fatalf("did not reconnect: calls=%d error=%v output=%s", calls, err, output)
			}
		})
	}
}

func TestDeviceLoginRefreshRejectionReconnectsInSameInvocation(t *testing.T) {
	for _, command := range []string{"init", "device-login"} {
		t.Run(command, func(t *testing.T) {
			credentials := newLockedDeviceCredentialStore()
			credentials.values["contract"] = credential.DeviceCredential{
				DeviceProfile: deviceSnapshotFixture(deviceAuthStateProfile()),
				Token:         &config.Token{AccessToken: "old-access", RefreshToken: "old-refresh", Expiry: fixedCLINow().Add(-time.Hour)},
			}
			output := &bytes.Buffer{}
			calls := 0
			app := newDeviceAuthStateTestApp(t, output, credentials, func(request *http.Request) (*http.Response, error) {
				calls++
				if err := request.ParseForm(); err != nil {
					t.Fatal(err)
				}
				switch calls {
				case 1:
					if request.Form.Get("grant_type") != "refresh_token" {
						t.Fatal("expected refresh first")
					}
					response := jsonResponse(`{"error":"invalid_grant"}`)
					response.StatusCode = http.StatusBadRequest
					return response, nil
				case 2:
					stored, err := credentials.Load("contract")
					if err != nil || stored.Token != nil || request.URL.Path != "/device" {
						t.Fatal("reconnect before credential cleanup")
					}
					return jsonResponse(`{"device_code":"new-device","user_code":"new","verification_uri_complete":"https://myaccount.qfei.cn/device?user_code=new","expires_in":600,"interval":1}`), nil
				case 3:
					stored, err := credentials.Load("contract")
					if err != nil || stored.Token != nil || request.Form.Get("device_code") != "new-device" {
						t.Fatal("old token resurrected or old device code used")
					}
					return jsonResponse(`{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`), nil
				default:
					t.Fatal("unexpected retry")
					return nil, errors.New("unexpected request")
				}
			})
			err := app.Run(context.Background(), []string{"auth", command})
			stored, loadErr := credentials.Load("contract")
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			if command == "init" {
				if err == nil || calls != 1 || stored.Token != nil {
					t.Fatalf("init must still require confirmation: calls=%d error=%v", calls, err)
				}
			} else if err != nil || calls != 3 || stored.Pending != nil || stored.Token == nil || stored.Token.AccessToken != "new-access" || !strings.Contains(output.String(), "Authorization: authorized") {
				t.Fatalf("one-click reconnect failed: calls=%d error=%v output=%s", calls, err, output)
			}
		})
	}
}

func TestDeviceLoginRecoveryFailsClosed(t *testing.T) {
	for _, scenario := range []string{"refresh-network", "refresh-clear-failed", "new-grant-failed", "pending-save-failed", "unknown-state"} {
		t.Run(scenario, func(t *testing.T) {
			base := newLockedDeviceCredentialStore()
			old := pendingCredential(credential.PendingStatusDenied)
			if strings.HasPrefix(scenario, "refresh") {
				old.Pending = nil
				old.Token = &config.Token{AccessToken: "old", RefreshToken: "old-refresh", Expiry: fixedCLINow().Add(-time.Hour)}
			}
			if scenario == "unknown-state" {
				old.Pending.Status = credential.PendingStatus("unsupported")
			}
			base.values["contract"] = cloneDeviceCredential(old)
			store := &reconnectFailStore{lockedDeviceCredentialStore: base, failSave: scenario == "refresh-clear-failed" || scenario == "pending-save-failed"}
			output := &bytes.Buffer{}
			calls := 0
			app := newDeviceAuthStateTestApp(t, output, store, func(_ *http.Request) (*http.Response, error) {
				calls++
				if scenario == "refresh-clear-failed" {
					response := jsonResponse(`{"error":"invalid_grant"}`)
					response.StatusCode = http.StatusBadRequest
					return response, nil
				}
				if scenario == "pending-save-failed" {
					return jsonResponse(`{"device_code":"new-device","user_code":"new","verification_uri_complete":"https://myaccount.qfei.cn/device?user_code=new","expires_in":600,"interval":1}`), nil
				}
				return nil, errors.New("network outcome unknown")
			})
			err := app.Run(context.Background(), []string{"auth", "device-login"})
			wantCalls := 1
			if scenario == "unknown-state" {
				wantCalls = 0
			}
			if err == nil || calls != wantCalls || strings.Contains(output.String(), "Authorization URL:") {
				t.Fatalf("not fail-closed: calls=%d error=%v output=%s", calls, err, output)
			}
			stored, err := base.Load("contract")
			if err != nil {
				t.Fatal(err)
			}
			if old.Pending != nil && (stored.Pending == nil || stored.Pending.DeviceCode != old.Pending.DeviceCode || stored.Pending.Status != old.Pending.Status) {
				t.Fatal("old pending discarded")
			}
			if old.Token != nil && (stored.Token == nil || stored.Token.AccessToken != old.Token.AccessToken) {
				t.Fatal("old token changed despite failure")
			}
		})
	}
}

type reconnectFailStore struct {
	*lockedDeviceCredentialStore
	failSave bool
}

func (s *reconnectFailStore) Save(name string, value credential.DeviceCredential) error {
	if s.failSave {
		return errors.New("secure storage unavailable")
	}
	return s.lockedDeviceCredentialStore.Save(name, value)
}

func TestDeviceLoginConcurrentReconnectDoesNotReplaceActiveOperation(t *testing.T) {
	for _, status := range []credential.PendingStatus{credential.PendingStatusUncertain, credential.PendingStatusPending} {
		t.Run(string(status), func(t *testing.T) { testDeviceLoginConcurrentReconnect(t, status) })
	}
}

func testDeviceLoginConcurrentReconnect(t *testing.T, status credential.PendingStatus) {
	store := newLockedDeviceCredentialStore()
	old := pendingCredential(status)
	old.Pending.PollIntervalSeconds = 1
	store.values["contract"] = old
	workspace := t.TempDir()
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := newDeviceAuthStateTestAppWithWorkspace(t, &bytes.Buffer{}, store, func(_ *http.Request) (*http.Response, error) {
		close(entered)
		<-release
		return nil, errors.New("request canceled")
	}, workspace)
	second := newDeviceAuthStateTestAppWithWorkspace(t, &bytes.Buffer{}, store, func(_ *http.Request) (*http.Response, error) {
		t.Error("concurrent reconnect sent a request")
		return nil, errors.New("unexpected request")
	}, workspace)
	done := make(chan error, 1)
	go func() { done <- first.Run(ctx, []string{"auth", "device-login"}) }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("first reconnect did not start: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("first reconnect did not start")
	}
	if err := second.Run(context.Background(), []string{"auth", "device-login"}); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("expected busy: %v", err)
	}
	cancel()
	unblock()
	if err := <-done; err == nil {
		t.Fatal("cancellation succeeded unexpectedly")
	}
}
