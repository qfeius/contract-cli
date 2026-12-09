package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"cn.qfei/contract-cli/internal/config"
	"cn.qfei/contract-cli/internal/credential"
)

// 环境地址独立于实现声明，用于验证配置发现、授权和业务请求都命中用户选择的目标。
var supportedEnvironmentTargets = []struct{ name, api, account string }{
	{"prod", "https://open.qfei.cn", "https://myaccount.qfei.cn"},
	{"dev", "https://dev-open.qtech.cn", "https://dev-myaccount.qtech.cn"},
	{"test", "https://test-open.qtech.cn", "https://test-myaccount.qtech.cn"},
	{"blue", "https://open-b.qfei.cn", "https://myaccount-b.qfei.cn"},
}

/*
supportedEnvironmentTestProfile 构造没有认证状态的指定环境配置，供环境切换和恢复测试使用。
入参 t（*testing.T）为测试上下文，environment（string）为受支持环境名；返回 config.Profile 为完整配置。
*/
func supportedEnvironmentTestProfile(t *testing.T, environment string) config.Profile {
	t.Helper()
	for _, target := range supportedEnvironmentTargets {
		if target.name == environment {
			profile := legacyNonProductionProfile(t, environment, target.api, target.account)
			profile.Name = "contract"
			profile.DefaultIdentity = config.IdentityUser
			profile.Identities.App = config.AppIdentity{}
			return profile
		}
	}
	t.Fatalf("unsupported test environment %q", environment)
	return config.Profile{}
}

/*
TestSupportedEnvironmentsAuthorizeAndQuery 验证四环境的配置发现、Device 授权、app 登录和业务请求全链路。
入参 t（*testing.T）为测试上下文；无返回值，使用模拟服务并断言目标地址、身份与快照恢复。
*/
func TestSupportedEnvironmentsAuthorizeAndQuery(t *testing.T) {
	for _, target := range supportedEnvironmentTargets {
		t.Run(target.name, func(t *testing.T) {
			store := config.NewStore(t.TempDir())
			credentials := &deviceMemoryCredentialStore{values: map[string]credential.DeviceCredential{}}
			profileName := "contract-" + target.name
			output := &bytes.Buffer{}
			workspace := t.TempDir()
			lookupEnv := func(name string) (string, bool) { return workspace, name == "SKILL_SESSION_WORKSPACE" }
			requests := 0
			app := New(Options{
				Store: store, Secrets: config.NewSecretsStore(t.TempDir()), CredentialStore: credentials,
				Stdout: output, Stderr: &bytes.Buffer{}, LookupEnv: lookupEnv,
				HTTPClient: &http.Client{Transport: productionRoundTripFunc(func(req *http.Request) (*http.Response, error) {
					requests++
					origin := req.URL.Scheme + "://" + req.URL.Host
					if origin == target.account {
						switch req.URL.Path {
						case "/.well-known/oauth-authorization-server/contract":
							return productionResponse(http.StatusOK, strings.ReplaceAll(productionAccountMetadata, productionAccountOrigin, target.account)), nil
						case "/api/public/oauth/device-authorization/contract":
							if err := req.ParseForm(); err != nil {
								t.Fatal(err)
							}
							if req.PostForm.Get("resource") != target.api {
								t.Fatalf("device resource = %q, want %s", req.PostForm.Get("resource"), target.api)
							}
							body := fmt.Sprintf(`{"device_code":"fixture-code","user_code":"fixture-user","verification_uri":"%s/device","verification_uri_complete":"%s/device?user_code=fixture-user","expires_in":600}`, target.account, target.account)
							return productionResponse(http.StatusOK, body), nil
						case "/api/public/oauth/token/contract":
							return productionResponse(http.StatusOK, `{"access_token":"fixture-user-token","refresh_token":"fixture-refresh","token_type":"Bearer","expires_in":3600}`), nil
						}
					}
					if origin != target.api {
						t.Fatalf("request escaped %s: %s", target.name, req.URL)
					}
					if req.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
						return productionResponse(http.StatusOK, `{"code":0,"tenant_access_token":"fixture-app-token","expire":3600}`), nil
					}
					wantToken := "fixture-user-token"
					if req.URL.Path == "/open-apis/contract/v1/contracts/fixture-contract" {
						wantToken = "fixture-app-token"
					}
					if req.Header.Get("Authorization") != "Bearer "+wantToken {
						t.Fatalf("wrong identity sent to %s", req.URL)
					}
					return productionResponse(http.StatusOK, `{"code":0,"data":{"items":[]}}`), nil
				})},
			})
			commands := [][]string{
				{"config", "add", "--env", target.name, "--name", profileName, "--output", "json"},
				{"auth", "init", "--profile", profileName},
				{"auth", "complete", "--profile", profileName},
				{"contract", "search", "--profile", profileName, "--as", "user", "--data", `{"page_size":1}`},
				{"api", "call", "--profile", profileName, "--as", "user", "--channel", "web", "GET", "/open-web/web/clm/contract/info"},
				{"auth", "login", "--profile", profileName, "--as", "app", "--app-id", "fixture-app", "--app-secret", "fixture-secret"},
				{"config", "add", "--env", target.name, "--name", profileName, "--output", "json"},
				{"contract", "get", "fixture-contract", "--profile", profileName, "--as", "app"},
			}
			for _, args := range commands {
				output.Reset()
				if err := app.Run(context.Background(), args); err != nil {
					t.Fatalf("%v: %v", args, err)
				}
				if args[0] == "config" {
					var result struct {
						OK   bool `json:"ok"`
						Data struct {
							Environment         string `json:"environment"`
							Resource            string `json:"resource"`
							AuthenticationReset bool   `json:"authentication_reset"`
						} `json:"data"`
					}
					if err := json.Unmarshal(output.Bytes(), &result); err != nil || !result.OK || result.Data.Environment != target.name || result.Data.Resource != target.api || result.Data.AuthenticationReset {
						t.Fatalf("wrong config JSON: %s; error=%v", output, err)
					}
				}
				if strings.Contains(output.String(), "fixture-user-token") || strings.Contains(output.String(), "fixture-app-token") {
					t.Fatal("credential leaked to command output")
				}
			}
			if requests != 8 {
				t.Fatalf("HTTP requests = %d, want 8", requests)
			}
			// 新任务仅持有原环境的加密 Device 快照时，应恢复相同地址，不能回退到 prod。
			restoredStore := config.NewStore(t.TempDir())
			restorer := New(Options{Store: restoredStore, CredentialStore: credentials, LookupEnv: lookupEnv, Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}})
			restored, err := restorer.loadDeviceAwareProfile(profileName)
			if err != nil || restored.Environment != target.name || restored.OpenPlatformBaseURL != target.api || restored.Resource != target.api || restored.Identities.User.TokenEndpoint != target.account+"/api/public/oauth/token/contract" {
				t.Fatalf("Device snapshot recovered into the wrong environment: %v", err)
			}
		})
	}
}
