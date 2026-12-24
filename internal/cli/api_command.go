package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"cn.qfei/contract-cli/internal/openplatform"
)

type apiCallOptions struct {
	commandOptions
	channel string
	headers http.Header
	query   url.Values
}

func (a *App) runAPI(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("missing api subcommand")
	}

	switch args[0] {
	case "call":
		return a.runAPICall(ctx, args[1:])
	default:
		return fmt.Errorf("unknown api subcommand %q", args[0])
	}
}

func (a *App) runAPICall(ctx context.Context, args []string) error {
	options, method, path, err := parseAPICallArgs(args)
	if err != nil {
		a.logger.Error("parse api call failed")
		return err
	}
	a.logger.Info("api call requested", "channel", options.channel, "method", method)
	switch options.channel {
	case "web":
		err = openplatform.ValidateOpenWebPath(path)
	case "open-api":
		err = openplatform.ValidateOpenAPIPath(path)
	case "":
		err = fmt.Errorf("--channel is required (web or open-api)")
	default:
		err = fmt.Errorf("unsupported api channel %q; use web or open-api", options.channel)
	}
	if err != nil {
		a.logger.Error("api call target rejected", "channel", options.channel)
		return err
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		a.logger.Error("api call method rejected", "channel", options.channel)
		if options.channel == "web" {
			return fmt.Errorf("unsupported Open Web method %q", method)
		}
		return fmt.Errorf("unsupported Open API method %q", method)
	}

	body, err := resolveRawBody(ctx, options.commandOptions)
	if err != nil {
		a.logger.Error("resolve api call body failed", "channel", options.channel, "method", method, "path", path, "error", err.Error())
		return err
	}
	a.logger.Info("dispatch api call", "channel", options.channel, "method", method, "path", path, "query_keys", len(options.query), "body_bytes", len(body))

	request := openplatform.Request{
		Method:            method,
		Path:              path,
		Query:             options.query,
		Headers:           options.headers,
		Body:              body,
		Raw:               options.raw,
		IdentityPolicy:    openplatform.IdentityPolicyUserOnly,
		RestrictRedirects: true,
	}
	if err = a.executeOpenPlatformCommandWithoutCommonQuery(ctx, options.commandOptions, request); err != nil {
		a.logger.Error("api call failed", "channel", options.channel, "method", method, "path", path)
		return err
	}
	return nil
}

func parseAPICallArgs(args []string) (apiCallOptions, string, string, error) {
	parsed, err := parseArgs(args, commonValueFlags("--channel", "--header", "--query"), commonBoolFlags())
	if err != nil {
		return apiCallOptions{}, "", "", err
	}
	if len(parsed.positionals) != 2 {
		return apiCallOptions{}, "", "", fmt.Errorf("usage: contract-cli api call [flags] <METHOD> <PATH>")
	}

	headers := make(http.Header)
	for _, value := range parsed.Strings("--header") {
		key, headerValue, ok := strings.Cut(value, ":")
		if !ok || strings.TrimSpace(key) == "" || strings.ContainsAny(value, "\r\n\x00") {
			return apiCallOptions{}, "", "", fmt.Errorf("invalid --header; expected Key: Value")
		}
		key = strings.TrimSpace(key)
		if isManagedAPIHeader(key) {
			return apiCallOptions{}, "", "", fmt.Errorf("header %q is managed by contract-cli and cannot be passed with --header", key)
		}
		headers.Add(key, strings.TrimSpace(headerValue))
	}

	query := make(url.Values)
	for _, value := range parsed.Strings("--query") {
		key, queryValue, ok := strings.Cut(value, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return apiCallOptions{}, "", "", fmt.Errorf("invalid --query %q; expected key=value", value)
		}
		query.Add(key, queryValue)
	}

	return apiCallOptions{
		commandOptions: parseCommandOptions(parsed),
		channel:        strings.TrimSpace(parsed.String("--channel")),
		headers:        headers,
		query:          query,
	}, parsed.positionals[0], parsed.positionals[1], nil
}

func isManagedAPIHeader(header string) bool {
	// Gateways may normalize underscores to hyphens. Reserve platform namespaces,
	// including internal context headers, rather than listing individual APIs.
	normalized := strings.ReplaceAll(strings.ToLower(header), "_", "-")
	for _, prefix := range []string{"x-qfei-", "z-", "x-gate-", "x-forwarded-", "x-user-", "x-tenant-", "x-employee-"} {
		if strings.HasPrefix(normalized, prefix) {
			return true
		}
	}
	switch normalized {
	case "authorization", "cookie", "proxy-authorization", "host", "forwarded", "x-real-ip",
		"sourcetype", "source-type", "user-id", "userid", "tenant-id", "tenantid", "employee-id", "employeeid",
		"x-user", "x-tenant", "x-employee", "x-userid", "x-tenantid", "x-employeeid",
		"traceparent", "tracestate", "x-log-id", "x-http-method-override", "x-method-override",
		"x-original-url", "x-rewrite-url", "connection", "transfer-encoding", "content-length":
		return true
	default:
		return false
	}
}
