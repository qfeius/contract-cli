package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"cn.qfei/contract-cli/internal/config"
	"cn.qfei/contract-cli/internal/credential"
)

const (
	productionEnvironment        = "prod"
	productionOpenPlatformURL    = "https://open.qfei.cn"
	productionAccountOrigin      = "https://myaccount.qfei.cn"
	productionOpenPlatformOrigin = "https://open.qfei.cn"
)

/*
profileOrigins 返回所选环境的固定业务与账号地址，供配置发现和凭据校验共用。
入参 profile（config.Profile）为待使用的配置；返回两个 HTTPS origin（string）及环境是否受支持（bool）。
*/
func profileOrigins(profile config.Profile) (string, string, bool) {
	switch strings.TrimSpace(profile.Environment) {
	case productionEnvironment:
		return productionOpenPlatformOrigin, productionAccountOrigin, true
	case "dev":
		return "https://dev-open.qtech.cn", "https://dev-myaccount.qtech.cn", true
	case "test":
		return "https://test-open.qtech.cn", "https://test-myaccount.qtech.cn", true
	case "blue":
		return "https://open-b.qfei.cn", "https://myaccount-b.qfei.cn", true
	default:
		return "", "", false
	}
}

/*
validateProductionProfile 按 profile 所选环境校验资源及认证端点，保留现有校验入口。
入参 profile（config.Profile）为配置；返回 error 表示环境或端点不合法。
*/
func validateProductionProfile(profile config.Profile) error {
	openOrigin, accountOrigin, supported := profileOrigins(profile)
	if !supported {
		return productionProfileError(profile.Name)
	}
	if !isExactEnvironmentResource(profile.OpenPlatformBaseURL, openOrigin) || !isExactEnvironmentResource(profile.Resource, openOrigin) {
		return productionProfileError(profile.Name)
	}
	openPlatformURLs := []string{
		profile.AppTokenEndpoint,
		profile.ProtectedResourceMetadataURL,
	}
	for _, rawURL := range openPlatformURLs {
		if !isProductionOriginURL(rawURL, openOrigin, false) {
			return productionProfileError(profile.Name)
		}
	}
	accountURLs := []string{
		profile.AuthorizationServerMetadataURL,
		profile.Identities.User.AuthorizationEndpoint,
		profile.Identities.User.DeviceAuthorizationEndpoint,
		profile.Identities.User.TokenEndpoint,
		profile.Identities.User.RevocationEndpoint,
		profile.Identities.User.RegistrationEndpoint,
	}
	for _, rawURL := range accountURLs {
		if !isProductionOriginURL(rawURL, accountOrigin, false) {
			return productionProfileError(profile.Name)
		}
	}
	return nil
}

// validateProductionDeviceCredential binds Device state to the actual target,
// even when the profile name and environment label have not changed.
func validateProductionDeviceCredential(profile config.Profile, stored credential.DeviceCredential) error {
	if stored.DeviceProfile == nil {
		if stored.Token != nil || stored.Pending != nil {
			return productionProfileError(profile.Name)
		}
		return nil
	}
	snapshot := stored.DeviceProfile
	if snapshot.Name != profile.Name || snapshot.Environment != profile.Environment ||
		snapshot.OpenPlatformBaseURL != profile.OpenPlatformBaseURL || snapshot.Resource != profile.Resource ||
		snapshot.ProtectedResourceMetadataURL != profile.ProtectedResourceMetadataURL ||
		snapshot.AuthorizationServerMetadataURL != profile.AuthorizationServerMetadataURL ||
		snapshot.DeviceAuthorizationEndpoint != profile.Identities.User.DeviceAuthorizationEndpoint ||
		snapshot.TokenEndpoint != profile.Identities.User.TokenEndpoint ||
		snapshot.RevocationEndpoint != profile.Identities.User.RevocationEndpoint ||
		snapshot.DeviceClientID != profile.Identities.User.DeviceClientID || snapshot.DeviceScope != profile.Identities.User.DeviceScope {
		return productionProfileError(profile.Name)
	}
	return validateProductionPendingTransaction(profile, stored.Pending)
}

func validateProductionPendingTransaction(profile config.Profile, pending *credential.PendingTransaction) error {
	_, accountOrigin, valid := profileOrigins(profile)
	if !valid || (pending != nil &&
		(pending.TokenEndpoint != profile.Identities.User.TokenEndpoint ||
			!isProductionOriginURL(pending.VerificationURIComplete, accountOrigin, false))) {
		return productionProfileError(profile.Name)
	}
	return nil
}

/*
isExactEnvironmentResource 拒绝非根路径、查询参数和不同环境的资源地址。
入参 rawURL、origin（string）为待校验地址和环境域名；返回 bool 表示是否匹配。
*/
func isExactEnvironmentResource(rawURL, origin string) bool {
	parsed, err := parseProductionURL(rawURL)
	if err != nil {
		return false
	}
	return parsed.Scheme+"://"+parsed.Host == origin &&
		(parsed.EscapedPath() == "" || parsed.EscapedPath() == "/") && parsed.RawQuery == ""
}

func isProductionOriginURL(rawURL, expectedOrigin string, required bool) bool {
	if strings.TrimSpace(rawURL) == "" {
		return !required
	}
	parsed, err := parseProductionURL(rawURL)
	if err != nil {
		return false
	}
	return parsed.Scheme+"://"+parsed.Host == expectedOrigin
}

func parseProductionURL(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return nil, errors.New("invalid production URL")
	}
	if parsed.Hostname() != strings.TrimSuffix(parsed.Hostname(), ".") {
		return nil, errors.New("trailing-dot hosts are not allowed")
	}
	return parsed, nil
}

/*
productionProfileError 返回环境配置不合法的统一错误，提示重新初始化 profile。
入参 profileName（string）为配置名；返回 error。
*/
func productionProfileError(profileName string) error {
	return fmt.Errorf(
		"profile %q has unsupported or mismatched environment endpoints; re-run `contract-cli config add --env <prod|dev|test|blue> --name %q` for the intended environment and authorize again",
		profileName, profileName,
	)
}

/*
withProductionNetworkGuard 允许已支持环境的请求，并阻止认证或业务请求跨源重定向。
入参 client（*http.Client）为原 HTTP 客户端，logger（*slog.Logger）为日志；返回 *http.Client 为带同源重定向检查的副本。
*/
func withProductionNetworkGuard(client *http.Client, logger *slog.Logger) *http.Client {
	guarded := *client
	logger.Debug("configure same-origin network guard")
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	guarded.Transport = productionGuardTransport{next: transport, logger: logger}
	guarded.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		logger.Debug("check request redirect", "host", request.URL.Hostname())
		if len(via) > 0 && (request.URL.Scheme != via[0].URL.Scheme || !strings.EqualFold(request.URL.Host, via[0].URL.Host)) {
			logger.Error("reject cross-origin redirect", "host", request.URL.Hostname())
			return errors.New("profile request cannot redirect to a different origin")
		}
		if client.CheckRedirect != nil {
			return client.CheckRedirect(request, via)
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
	return &guarded
}

type productionGuardTransport struct {
	next   http.RoundTripper
	logger *slog.Logger
}

/*
RoundTrip 发送已由 profile 校验的环境请求并记录传输失败。
入参 request（*http.Request）为请求；返回 *http.Response 和 error 为底层传输结果。
*/
func (transport productionGuardTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	host := strings.ToLower(strings.TrimSuffix(request.URL.Hostname(), "."))
	// 具体端点由 profileOrigins 和配置校验限定；不再按域名一律屏蔽非生产环境。
	transport.logger.Debug("production network request", "method", request.Method, "host", host)
	response, err := transport.next.RoundTrip(request)
	if err != nil {
		transport.logger.Error("production network request failed", "method", request.Method, "host", host)
	}
	return response, err
}

/*
loadProductionDeviceCredential 加载并按配置环境校验凭据。
入参 profile（config.Profile）为配置、store（credential.Store）为凭据库；返回凭据和 error。
*/
func (a *App) loadProductionDeviceCredential(profile config.Profile, store credential.Store) (credential.DeviceCredential, error) {
	stored, err := store.Load(profile.Name)
	if err != nil {
		return credential.DeviceCredential{}, err
	}
	if err := validateProductionDeviceCredential(profile, stored); err != nil {
		a.logger.Error("reject mismatched Device credential", "profile", profile.Name, "error", err.Error())
		return credential.DeviceCredential{}, err
	}
	return stored, nil
}

/*
validateProductionDeviceCredentialIfAvailable 在凭据库可用时校验环境一致性。
入参 profile（config.Profile）为配置；返回 error。
*/
func (a *App) validateProductionDeviceCredentialIfAvailable(profile config.Profile) error {
	store, available, err := a.deviceCredentialStoreIfAvailable()
	if err != nil || !available {
		return err
	}
	stored, err := store.Load(profile.Name)
	if errors.Is(err, credential.ErrCredentialNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := validateProductionDeviceCredential(profile, stored); err != nil {
		a.logger.Error("reject mismatched Device credential", "profile", profile.Name, "error", err.Error())
		return err
	}
	return nil
}

func (a *App) deviceCredentialStoreIfAvailable() (credential.Store, bool, error) {
	if a.credentialStore != nil {
		return a.credentialStore, true, nil
	}
	for _, name := range []string{"SKILL_SESSION_WORKSPACE", "CODEBUDDY_SESSION_ID", "SESSION_ID"} {
		if value, ok := a.lookupEnv(name); ok && strings.TrimSpace(value) != "" {
			store, err := a.deviceCredentials()
			return store, err == nil, err
		}
	}
	// Native desktop clients can use the user keyring without session variables.
	// Unknown runtimes still support config commands without a Device store.
	runtimeContext, err := a.resolveDeviceRuntime()
	if err == nil && runtimeContext.Kind == credential.DeviceRuntimeLocalUser {
		store, err := a.deviceCredentials()
		return store, err == nil, err
	}
	return nil, false, nil
}

/*
productionProfileRequiresReset 判断配置或凭据环境不合法时是否需要重置认证。
入参 profile（config.Profile）为旧配置；返回是否重置（bool）和 error。
*/
func (a *App) productionProfileRequiresReset(profile config.Profile) (bool, error) {
	if validateProductionProfile(profile) != nil || config.ValidateCredentialBinding(profile) != nil {
		return true, nil
	}
	store, available, err := a.deviceCredentialStoreIfAvailable()
	if err != nil || !available {
		return false, err
	}
	stored, err := store.Load(profile.Name)
	if errors.Is(err, credential.ErrCredentialNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return validateProductionDeviceCredential(profile, stored) != nil, nil
}

func (a *App) clearProfileAuthenticationState(ctx context.Context, target config.Profile) (err error) {
	profileName := target.Name
	var outcome *localCommandOutcome
	defer func() { err = withCompletedLocalCommand(ctx, err, outcome) }()
	a.logger.Info("clear changed profile authentication state", "profile", profileName)
	if err := ctx.Err(); err != nil {
		return err
	}
	store, available, err := a.deviceCredentialStoreIfAvailable()
	if err != nil {
		return err
	}
	resetDevice := false
	if available {
		release, acquired, err := a.tryDeviceAuthorizationOperation(profileName)
		if err != nil {
			return err
		}
		if !acquired {
			return errors.New("device credential operation in progress; retry configuration reset after it finishes")
		}
		defer release()
		stored, loadErr := store.Load(profileName)
		if loadErr != nil && !errors.Is(loadErr, credential.ErrCredentialNotFound) {
			return loadErr
		}
		resetDevice = loadErr == nil && validateProductionDeviceCredential(target, stored) != nil
		if loadErr == nil && !resetDevice {
			a.logger.Info("preserve matching Device credential during profile reset", "profile", profileName)
		}
	}
	if err := a.secrets.Delete(config.AppSecretKey(profileName)); err != nil {
		a.logger.Error("clear app secret failed", "profile", profileName, "error", err.Error())
		return err
	}
	outcome = &localCommandOutcome{Operation: "config add", Result: map[string]any{"profile": profileName, "app_secret_cleared": true, "profile_saved": false}}
	if err := ctx.Err(); err != nil {
		return err
	}
	if resetDevice {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := store.Delete(profileName); err != nil {
			a.logger.Error("clear Device credential failed", "profile", profileName, "error", err.Error())
			return err
		}
		outcome = &localCommandOutcome{Operation: "config add", Result: map[string]any{"profile": profileName, "app_secret_cleared": true, "device_credentials_cleared": true, "profile_saved": false}}
	}
	return ctx.Err()
}
