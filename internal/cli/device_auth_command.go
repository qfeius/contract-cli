package cli

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cn.qfei/contract-cli/internal/config"
	"cn.qfei/contract-cli/internal/credential"
	"cn.qfei/contract-cli/internal/oauth"
	"github.com/skip2/go-qrcode"
)

type deviceAuthOutput struct {
	Status                  string `json:"status"`
	CredentialScope         string `json:"credential_scope,omitempty"`
	VerificationURIComplete string `json:"verification_uri_complete,omitempty"`
	QRCodePath              string `json:"qr_code_path,omitempty"`
	QRCodeDataURI           string `json:"qr_code_data_uri,omitempty"`
	ExpiresAt               string `json:"expires_at,omitempty"`
	ExpiresAtDisplay        string `json:"expires_at_display,omitempty"`
	pollInterval            time.Duration
	slowDown                bool
}

const (
	authorizationQRCodeSize          = 320
	authorizationQRCodeDataURIPrefix = "data:image/png;base64,"
)

type authorizationQRCode struct {
	Path    string
	DataURI string
}

/*
runAuthDeviceInit 发起 Device 授权并保存状态，授权链接须匹配配置环境。
入参 ctx（context.Context）为上下文，args（[]string）为命令参数；返回 error。
*/
func (a *App) runAuthDeviceInit(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("auth init", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var profileName, outputFormat string
	var restart bool
	flags.StringVar(&profileName, "profile", "", "profile name")
	flags.StringVar(&outputFormat, "output", "json", "output format: json")
	flags.BoolVar(&restart, "restart", false, "replace an existing Device authorization after explicit user confirmation")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if outputFormat != "json" {
		return errors.New("auth init only supports --output json")
	}
	return a.startDeviceAuthorization(ctx, profileName, restart, false, a.writeDeviceAuthOutput)
}

// allowReconnect is exclusive to a new, user-triggered device-login invocation.
func (a *App) startDeviceAuthorization(ctx context.Context, profileName string, restart, allowReconnect bool, emit func(deviceAuthOutput) error) error {
	profile, err := a.loadDeviceAwareProfile(profileName)
	if err != nil {
		return err
	}
	user := profile.Identities.User
	if user.DeviceAuthorizationEndpoint == "" || user.TokenEndpoint == "" || user.DeviceClientID == "" || user.DeviceScope == "" || profile.Resource == "" {
		return fmt.Errorf("device authorization is not configured for profile %q; run `contract-cli config add --env %s --name %s` first", profile.Name, profile.Environment, profile.Name)
	}
	store, err := a.deviceCredentials()
	if err != nil {
		return err
	}
	existing, loadErr := a.loadProductionDeviceCredential(profile, store)
	if loadErr != nil && !errors.Is(loadErr, credential.ErrCredentialNotFound) {
		return loadErr
	}
	release, acquired, err := a.tryDeviceAuthorizationOperation(profile.Name)
	if err != nil {
		return err
	}
	if !acquired {
		return emit(deviceAuthOutput{Status: "busy"})
	}
	defer release()

	existing, loadErr = a.loadProductionDeviceCredential(profile, store)
	if loadErr != nil && !errors.Is(loadErr, credential.ErrCredentialNotFound) {
		return loadErr
	}
	if restart && (errors.Is(loadErr, credential.ErrCredentialNotFound) || existing.Pending == nil) {
		return errors.New("no device authorization to restart; run `contract-cli auth init --output json` without --restart")
	}
	if allowReconnect && !restart && deviceLoginNeedsNewAuthorization(existing.Pending, a.now()) {
		a.logger.Info("device login reconnecting previous authorization", "profile", profile.Name, "previous_status", existing.Pending.EffectiveStatus())
		restart = true
	}
	if allowReconnect && !restart && existing.Pending != nil && existing.Pending.EffectiveStatus() == credential.PendingStatusPending {
		// The browser may have finished while the previous CLI process was absent.
		// Check before exposing the old URL, holding the lock through any replacement.
		checked, err := a.recheckDeviceLoginPendingUnderLock(ctx, profile, store, existing)
		if err != nil {
			return err
		}
		switch checked.Status {
		case "succeeded":
			return emit(deviceAuthOutput{Status: "authorized"})
		case "pending":
		case "denied", "expired", "restart_required":
			a.logger.Info("device login replacing old grant rejected by server", "profile", profile.Name, "status", checked.Status)
			restart = true
		default:
			return deviceLoginStateError(checked.Status)
		}
		existing, err = a.loadProductionDeviceCredential(profile, store)
		if err != nil {
			return err
		}
	}
	if !restart && existing.Pending == nil {
		reused, err := a.reuseDeviceAuthorization(ctx, profile, store, existing, emit)
		if allowReconnect && errors.Is(err, ErrDeviceReauthorizationRequired) {
			// Refresh invalid_grant has already saved the cleared token. Never
			// persist the pre-refresh copy while creating the new pending grant.
			existing, err = a.loadProductionDeviceCredential(profile, store)
			if err != nil {
				return err
			}
			if existing.Token != nil || existing.Pending != nil {
				return errors.New("device credentials changed during reconnect; check authorization status before connecting again")
			}
			a.logger.Info("device login reconnecting after rejected refresh", "profile", profile.Name)
		} else if reused || err != nil {
			return err
		}
	}
	if !restart && existing.Pending != nil {
		return a.writeExistingDeviceAuthorization(profile.Name, store, existing, emit)
	}

	a.logger.Info("device authorization init started", "profile", profile.Name, "environment", profile.Environment)
	response, err := oauth.StartDeviceAuthorization(ctx, a.httpClient, oauth.DeviceAuthorizationRequest{
		Endpoint: user.DeviceAuthorizationEndpoint,
		ClientID: user.DeviceClientID,
		Scope:    user.DeviceScope,
		Resource: profile.Resource,
	})
	if oauth.IsDeviceGrantRequestNotSent(err) {
		a.logger.Warn("retrying device authorization init after tcp connection failure", "profile", profile.Name, "error", err.Error())
		response, err = oauth.StartDeviceAuthorization(ctx, a.httpClient, oauth.DeviceAuthorizationRequest{
			Endpoint: user.DeviceAuthorizationEndpoint,
			ClientID: user.DeviceClientID,
			Scope:    user.DeviceScope,
			Resource: profile.Resource,
		})
	}
	if err != nil {
		a.logger.Error("device authorization init failed", "profile", profile.Name, "error", err.Error())
		return err
	}
	// 授权链接必须属于 profile 所选环境，防止跨环境登录。
	_, accountOrigin, _ := profileOrigins(profile)
	if !isProductionOriginURL(response.VerificationURIComplete, accountOrigin, true) {
		return productionProfileError(profile.Name)
	}
	expiresAt := a.now().Add(time.Duration(response.ExpiresIn) * time.Second)
	profile.DefaultIdentity = config.IdentityUser
	profile.Identities.User.AuthMode = config.UserAuthModeDevice
	profile.Identities.User.Token = nil
	existing.Pending = &credential.PendingTransaction{
		Status: credential.PendingStatusPending, DeviceCode: response.DeviceCode,
		VerificationURIComplete: response.VerificationURIComplete, TokenEndpoint: user.TokenEndpoint,
		ClientID: user.DeviceClientID, ExpiresAt: expiresAt,
		PollIntervalSeconds: response.Interval,
		NextPollAt:          a.now().Add(deviceLoginInterval(response.Interval)),
	}
	existing.DeviceProfile = snapshotDeviceProfile(profile)
	if err := store.Save(profile.Name, existing); err != nil {
		return err
	}
	qrCode, err := a.writeAuthorizationQRCode(profile.Name, response.VerificationURIComplete)
	if err != nil {
		return err
	}
	if err := a.store.SaveProfile(profile); err != nil {
		return err
	}
	a.logger.Info("device authorization init completed", "profile", profile.Name, "expires_at", expiresAt.Format(time.RFC3339))
	return emit(deviceAuthOutput{
		Status: "pending", VerificationURIComplete: response.VerificationURIComplete,
		QRCodePath: qrCode.Path, QRCodeDataURI: qrCode.DataURI, ExpiresAt: expiresAt.Format(time.RFC3339),
		ExpiresAtDisplay: formatDeviceAuthorizationExpiry(expiresAt),
		pollInterval:     deviceLoginInterval(response.Interval),
	})
}

func (a *App) runAuthDeviceComplete(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("auth complete", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var profileName, outputFormat string
	flags.StringVar(&profileName, "profile", "", "profile name")
	flags.StringVar(&outputFormat, "output", "json", "output format: json")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if outputFormat != "json" {
		return errors.New("auth complete only supports --output json")
	}
	return a.completeDeviceAuthorization(ctx, profileName, "", a.writeDeviceAuthOutput)
}

func (a *App) completeDeviceAuthorization(ctx context.Context, profileName, expectedURI string, emit func(deviceAuthOutput) error) error {
	profile, err := a.loadDeviceAwareProfile(profileName)
	if err != nil {
		return err
	}
	store, err := a.deviceCredentials()
	if err != nil {
		return err
	}
	if _, err := a.loadProductionDeviceCredential(profile, store); err != nil {
		return err
	}
	release, acquired, err := a.tryDeviceAuthorizationOperation(profile.Name)
	if err != nil {
		return err
	}
	if !acquired {
		return emit(deviceAuthOutput{Status: "busy"})
	}
	defer release()

	return a.completeDeviceAuthorizationUnderLock(ctx, profile, store, expectedURI, emit)
}

// The caller owns the profile operation lock for the entire check and persistence.
func (a *App) completeDeviceAuthorizationUnderLock(ctx context.Context, profile config.Profile, store credential.Store, expectedURI string, emit func(deviceAuthOutput) error) error {
	stored, err := a.loadProductionDeviceCredential(profile, store)
	if err != nil {
		return err
	}
	if stored.Pending == nil {
		return errors.New("no pending device authorization; run `contract-cli auth init --output json` first")
	}
	if expectedURI != "" && stored.Pending.VerificationURIComplete != expectedURI {
		return errors.New("device authorization changed while waiting; start again only after user confirmation")
	}
	switch stored.Pending.EffectiveStatus() {
	case credential.PendingStatusChecking:
		stored.Pending.Status = credential.PendingStatusUncertain
		if err := store.Save(profile.Name, stored); err != nil {
			return fmt.Errorf("mark interrupted device authorization as uncertain: %w", err)
		}
		return emit(deviceAuthOutput{Status: "uncertain"})
	case credential.PendingStatusUncertain:
		return emit(deviceAuthOutput{Status: "uncertain"})
	case credential.PendingStatusDenied:
		return emit(deviceAuthOutput{Status: "denied"})
	case credential.PendingStatusExpired:
		return emit(deviceAuthOutput{Status: "expired"})
	case credential.PendingStatusInvalidGrant:
		return emit(deviceAuthOutput{Status: "restart_required"})
	case credential.PendingStatusPending:
		// Only a known pending state may reach the Token Endpoint.
	default:
		return fmt.Errorf("unsupported pending device authorization status %q", stored.Pending.Status)
	}
	if !a.now().Before(stored.Pending.ExpiresAt) {
		stored.Pending.Status = credential.PendingStatusExpired
		if err := store.Save(profile.Name, stored); err != nil {
			return err
		}
		return emit(deviceAuthOutput{Status: "expired"})
	}

	stored.Pending.Status = credential.PendingStatusChecking
	if err := store.Save(profile.Name, stored); err != nil {
		return fmt.Errorf("mark device authorization check in progress: %w", err)
	}
	a.logger.Info("device authorization complete check started", "profile", profile.Name)
	token, err := oauth.CompleteDeviceAuthorization(ctx, a.httpClient, oauth.DeviceTokenRequest{
		Endpoint: stored.Pending.TokenEndpoint, ClientID: stored.Pending.ClientID, DeviceCode: stored.Pending.DeviceCode,
	})
	if err != nil {
		switch {
		case oauth.IsDeviceGrantError(err, "authorization_pending"):
			stored.Pending.Status = credential.PendingStatusPending
			stored.Pending.NextPollAt = a.now().Add(deviceLoginInterval(stored.Pending.PollIntervalSeconds))
			if saveErr := store.Save(profile.Name, stored); saveErr != nil {
				return fmt.Errorf("restore pending device authorization: %w", saveErr)
			}
			return emit(deviceAuthOutput{Status: "pending"})
		case oauth.IsDeviceGrantError(err, "slow_down"):
			stored.Pending.Status = credential.PendingStatusPending
			stored.Pending.PollIntervalSeconds = int64(min(deviceLoginInterval(stored.Pending.PollIntervalSeconds)+5*time.Second, maxDeviceLoginWait) / time.Second)
			stored.Pending.NextPollAt = a.now().Add(deviceLoginInterval(stored.Pending.PollIntervalSeconds))
			a.logger.Info("device authorization polling slowed down", "profile", profile.Name)
			if saveErr := store.Save(profile.Name, stored); saveErr != nil {
				return fmt.Errorf("restore slowed down device authorization: %w", saveErr)
			}
			return emit(deviceAuthOutput{Status: "pending", slowDown: true})
		case oauth.IsDeviceGrantError(err, "access_denied"):
			stored.Pending.Status = credential.PendingStatusDenied
			if saveErr := store.Save(profile.Name, stored); saveErr != nil {
				return fmt.Errorf("save denied device authorization: %w", saveErr)
			}
			return emit(deviceAuthOutput{Status: "denied"})
		case oauth.IsDeviceGrantError(err, "expired_token"):
			stored.Pending.Status = credential.PendingStatusExpired
			if saveErr := store.Save(profile.Name, stored); saveErr != nil {
				return fmt.Errorf("save expired device authorization: %w", saveErr)
			}
			return emit(deviceAuthOutput{Status: "expired"})
		case oauth.IsDeviceGrantError(err, "invalid_grant"):
			stored.Pending.Status = credential.PendingStatusInvalidGrant
			if saveErr := store.Save(profile.Name, stored); saveErr != nil {
				return fmt.Errorf("save rejected device authorization: %w", saveErr)
			}
			return emit(deviceAuthOutput{Status: "restart_required"})
		default:
			a.logger.Error("device authorization complete check failed", "profile", profile.Name, "error", err.Error())
			stored.Pending.Status = credential.PendingStatusUncertain
			if saveErr := store.Save(profile.Name, stored); saveErr != nil {
				return fmt.Errorf("save uncertain device authorization after failed Token Endpoint request: %w", saveErr)
			}
			return emit(deviceAuthOutput{Status: "uncertain"})
		}
	}
	stored.Pending = nil
	stored.Token = token
	if err := store.Save(profile.Name, stored); err != nil {
		a.logger.Error("save completed device authorization failed", "profile", profile.Name, "error", err.Error())
		return fmt.Errorf(
			"save completed device credential for profile %q: authorization result is uncertain; do not retry auth complete; fix secure credential storage and restart authorization only after user confirmation: %w",
			profile.Name,
			err,
		)
	}
	a.logger.Info("device authorization complete succeeded", "profile", profile.Name, "expires_at", token.Expiry.Format(time.RFC3339))
	return emit(deviceAuthOutput{
		Status: "succeeded", ExpiresAt: token.Expiry.Format(time.RFC3339),
		ExpiresAtDisplay: formatDeviceAuthorizationExpiry(token.Expiry),
	})
}

func (a *App) writeExistingDeviceAuthorization(profileName string, store credential.Store, existing credential.DeviceCredential, emit func(deviceAuthOutput) error) error {
	pending := existing.Pending
	if pending == nil {
		return errors.New("device authorization state is missing")
	}
	switch pending.EffectiveStatus() {
	case credential.PendingStatusPending:
		if !a.now().Before(pending.ExpiresAt) {
			pending.Status = credential.PendingStatusExpired
			if err := store.Save(profileName, existing); err != nil {
				return fmt.Errorf("save expired device authorization: %w", err)
			}
			return emit(deviceAuthOutput{Status: "expired"})
		}
		if strings.TrimSpace(pending.VerificationURIComplete) == "" {
			return emit(deviceAuthOutput{Status: "restart_required"})
		}
		qrCode, err := a.writeAuthorizationQRCode(profileName, pending.VerificationURIComplete)
		if err != nil {
			return err
		}
		return emit(deviceAuthOutput{
			Status: "pending", VerificationURIComplete: pending.VerificationURIComplete,
			QRCodePath: qrCode.Path, QRCodeDataURI: qrCode.DataURI, ExpiresAt: pending.ExpiresAt.Format(time.RFC3339),
			ExpiresAtDisplay: formatDeviceAuthorizationExpiry(pending.ExpiresAt),
			pollInterval:     deviceLoginInterval(pending.PollIntervalSeconds),
		})
	case credential.PendingStatusChecking, credential.PendingStatusUncertain:
		return emit(deviceAuthOutput{Status: "uncertain"})
	case credential.PendingStatusDenied:
		return emit(deviceAuthOutput{Status: "denied"})
	case credential.PendingStatusExpired:
		return emit(deviceAuthOutput{Status: "expired"})
	case credential.PendingStatusInvalidGrant:
		return emit(deviceAuthOutput{Status: "restart_required"})
	default:
		return fmt.Errorf("unsupported pending device authorization status %q", pending.Status)
	}
}

func formatDeviceAuthorizationExpiry(expiresAt time.Time) string {
	beijingTime := time.FixedZone("Beijing Time", 8*60*60)
	return expiresAt.In(beijingTime).Format("2006-01-02 15:04:05")
}

func (a *App) tryDeviceAuthorizationOperation(profileName string) (func(), bool, error) {
	lock, err := a.deviceAuthorizationLock(profileName)
	if err != nil {
		return nil, false, err
	}
	locked, err := lock.TryLock()
	if err != nil {
		return nil, false, fmt.Errorf("acquire device authorization lock: %w", err)
	}
	if !locked {
		return nil, false, nil
	}
	return func() {
		if unlockErr := lock.Unlock(); unlockErr != nil {
			a.logger.Error("release device authorization lock failed", "profile", profileName, "error", unlockErr.Error())
		}
	}, true, nil
}

func (a *App) deviceCredentials() (credential.Store, error) {
	if a.credentialStore != nil {
		return a.credentialStore, nil
	}
	runtimeContext, err := a.resolveDeviceRuntime()
	if err != nil {
		return nil, err
	}
	store, err := credential.NewStore(credential.Options{LookupEnv: a.lookupEnv, Keyring: a.credentialKeyring, Runtime: &runtimeContext})
	if err != nil {
		return nil, err
	}
	return store, nil
}

func (a *App) writeAuthorizationQRCode(profileName, verificationURI string) (authorizationQRCode, error) {
	runtimeContext, err := a.resolveDeviceRuntime()
	if err != nil {
		return authorizationQRCode{}, err
	}
	baseDir := ""
	artifactNamespace := profileName
	filePrefix := "device-auth-"
	switch runtimeContext.Kind {
	case credential.DeviceRuntimeDoubaoCloud:
		baseDir = filepath.Join(runtimeContext.Workspace, ".contract-cli", "artifacts")
	case credential.DeviceRuntimeDoubaoWorkTask:
		baseDir = runtimeContext.Workspace
		artifactNamespace = runtimeContext.SessionNamespace + "\x00" + profileName
		filePrefix = "contract-cli-device-auth-"
	case credential.DeviceRuntimeWorkBuddy, credential.DeviceRuntimeLocalUser:
		cacheDir, err := os.UserCacheDir()
		if err != nil {
			return authorizationQRCode{}, fmt.Errorf("resolve qr cache directory: %w", err)
		}
		baseDir = filepath.Join(cacheDir, "contract-cli", "artifacts")
		// Keep the existing WorkBuddy namespace stable for backward compatibility.
		artifactNamespace += "\x00" + runtimeContext.SessionID
	default:
		return authorizationQRCode{}, fmt.Errorf("unsupported Device runtime %q", runtimeContext.Kind)
	}
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return authorizationQRCode{}, fmt.Errorf("create qr directory: %w", err)
	}
	digest := sha256.Sum256([]byte(artifactNamespace))
	path := filepath.Join(baseDir, filePrefix+hex.EncodeToString(digest[:8])+".png")
	pngBytes, err := qrcode.Encode(verificationURI, qrcode.Medium, authorizationQRCodeSize)
	if err != nil {
		return authorizationQRCode{}, fmt.Errorf("encode authorization qr code: %w", err)
	}
	if err := os.WriteFile(path, pngBytes, 0o600); err != nil {
		return authorizationQRCode{}, fmt.Errorf("write authorization qr code: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return authorizationQRCode{}, fmt.Errorf("set qr code permissions: %w", err)
	}
	return authorizationQRCode{
		Path:    path,
		DataURI: authorizationQRCodeDataURIPrefix + base64.StdEncoding.EncodeToString(pngBytes),
	}, nil
}
