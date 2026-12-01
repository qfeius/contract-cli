package cli

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"cn.qfei/contract-cli/internal/config"
	"cn.qfei/contract-cli/internal/credential"
)

/*
TestConfigAddRejectsUnknownPresetBeforeNetworkRequest 验证扩展环境后未知预设仍不发送发现请求。
入参 t（*testing.T）为测试上下文；无返回值，断言 preview 不被当作 blue。
*/
func TestConfigAddRejectsUnknownPresetBeforeNetworkRequest(t *testing.T) {
	requestCount := 0
	app := New(Options{
		Store: config.NewStore(t.TempDir()),
		HTTPClient: &http.Client{Transport: productionRoundTripFunc(func(*http.Request) (*http.Response, error) {
			requestCount++
			return nil, errors.New("network request must not run")
		})},
	})

	err := app.Run(context.Background(), []string{"config", "add", "--env", "preview"})
	if err == nil || err.Error() != `unsupported environment "preview"; supported environments: prod, dev, test, blue` {
		t.Fatalf("config add preview error = %v", err)
	}
	if requestCount != 0 {
		t.Fatalf("network request count = %d, want 0", requestCount)
	}
}

func TestSelfConsistentNonProductionProfilesAreRejected(t *testing.T) {
	for _, environment := range []string{"prod", "test", "dev", "blue", "custom"} {
		t.Run(environment, func(t *testing.T) {
			profile := legacyNonProductionProfile(t, environment, "https://configured-api.example", "https://configured-account.example")
			store := config.NewStore(t.TempDir())
			if err := store.UpsertProfile(profile, true); err != nil {
				t.Fatal(err)
			}
			app := New(Options{
				Store: store, CredentialStore: &deviceMemoryCredentialStore{values: map[string]credential.DeviceCredential{}},
				HTTPClient: &http.Client{Transport: productionRoundTripFunc(func(*http.Request) (*http.Response, error) {
					t.Fatal("loading the profile must not send a request")
					return nil, errors.New("unexpected request")
				})},
			})
			if _, err := app.loadDeviceAwareProfile(profile.Name); err == nil {
				t.Fatal("accepted self-consistent non-production profile")
			}
		})
	}
}

/*
TestSelfConsistentCustomDeviceSnapshotCannotBeRecovered 验证自定义地址不能伪装成受支持的 blue 快照。
入参 t（*testing.T）为测试上下文；无返回值，断言非法快照不恢复、不发请求。
*/
func TestSelfConsistentCustomDeviceSnapshotCannotBeRecovered(t *testing.T) {
	profile := legacyNonProductionProfile(t, "blue", "https://configured-api.example", "https://configured-account.example")
	store := config.NewStore(t.TempDir())
	workspace := t.TempDir()
	app := New(Options{
		Store: store, LookupEnv: func(name string) (string, bool) { return workspace, name == "SKILL_SESSION_WORKSPACE" },
		CredentialStore: &deviceMemoryCredentialStore{values: map[string]credential.DeviceCredential{
			profile.Name: {DeviceProfile: snapshotDeviceProfile(profile)},
		}},
		HTTPClient: &http.Client{Transport: productionRoundTripFunc(func(*http.Request) (*http.Response, error) {
			t.Fatal("recovering the snapshot must not send a request")
			return nil, errors.New("unexpected request")
		})},
	})
	if _, err := app.loadDeviceAwareProfile(profile.Name); err == nil {
		t.Fatal("accepted non-production snapshot")
	}
	if _, found, err := store.LookupProfile(profile.Name); err != nil || found {
		t.Fatalf("rejected snapshot was persisted: found=%v error=%v", found, err)
	}
}
