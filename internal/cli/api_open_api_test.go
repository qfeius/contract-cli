package cli_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cn.qfei/contract-cli/internal/cli"
	"cn.qfei/contract-cli/internal/config"
	"cn.qfei/contract-cli/internal/openplatform"
)

func genericAPIApp(t *testing.T, rt roundTripFunc) (*cli.App, *bytes.Buffer) {
	t.Helper()
	store := config.NewStore(t.TempDir())
	profile := apiWebTestProfile()
	profile.DefaultIdentity = config.IdentityApp
	profile.Identities.App.Token = &config.Token{AccessToken: "app-token", Expiry: time.Now().Add(time.Hour)}
	if err := store.UpsertProfile(profile, true); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	return cli.New(cli.Options{Store: store, Stdout: &out, Stderr: io.Discard,
		HTTPClient: &http.Client{Transport: rt}}), &out
}

func TestOpenAPICallUsesUserAndOnlyExplicitQuery(t *testing.T) {
	for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			const path = "/open-apis/another-product/v2/records"
			calls := 0
			app, out := genericAPIApp(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != method || r.URL.Path != path || r.URL.Host != "open.qfei.cn" ||
					r.Header.Get("Authorization") != "Bearer user-token" || r.Header.Get("X-Business-Header") != "value" {
					t.Fatalf("unexpected request or identity: %s %s", r.Method, r.URL)
				}
				if q := r.URL.Query(); len(q) != 1 || strings.Join(q["filter"], ",") != "a&b,研发 +" {
					t.Fatalf("unexpected query %v", q)
				}
				if method == "HEAD" {
					return jsonResponse(""), nil
				}
				return jsonResponse(`{"code":0,"data":[]}`), nil
			})
			err := app.Run(context.Background(), []string{"api", "call", "--channel=open-api", strings.ToLower(method), path,
				"--query", "filter=a&b", "--query=filter=研发 +", "--header", "X-Business-Header: value", "--output", "json"})
			if err != nil || calls != 1 || (method != "HEAD" && !strings.Contains(out.String(), `"data": []`)) {
				t.Fatalf("calls=%d err=%v output=%s", calls, err, out)
			}
		})
	}
}

func TestOpenAPICallPassesOpaqueMCPBodyAndCursor(t *testing.T) {
	const path = "/open-apis/contract/v1/mcp/example/search"
	const body = `{"page_size":1,"page_token":"aa+/==","id":9007199254740993}`
	const response = `{"code":0,"data":{"page_token":"opaque+/==","items":[]}}`
	file := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	for _, source := range [][]string{{"--input-file", file}, {"--data", body}} {
		app, out := genericAPIApp(t, func(r *http.Request) (*http.Response, error) {
			got, err := io.ReadAll(r.Body)
			if err != nil || string(got) != body || r.URL.Path != path || r.URL.RawQuery != "" ||
				r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Authorization") != "Bearer user-token" ||
				r.Header.Get("X-Qfei-Cooperation-Record-Cursor-Context") != "" {
				t.Fatalf("unexpected MCP request: %s %s %v", r.URL, got, err)
			}
			return jsonResponse(response), nil
		})
		args := []string{"api", "call", "--channel", "open-api", "--as", "user", "--profile", "contract", "POST", path, "--raw"}
		if err := app.Run(context.Background(), append(args, source...)); err != nil || strings.TrimSpace(out.String()) != response {
			t.Fatalf("%s: err=%v output=%s", source[0], err, out)
		}
	}
}

func TestOpenAPICallRejectsUnsafeInputBeforeDispatch(t *testing.T) {
	app, _ := genericAPIApp(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("unexpected request")
		return nil, nil
	})
	reject := func(expect string, args ...string) {
		t.Helper()
		err := app.Run(context.Background(), append([]string{"api", "call", "--channel", "open-api"}, args...))
		if err == nil || !strings.Contains(err.Error(), expect) || strings.Contains(err.Error(), "sensitive-value") {
			t.Errorf("expected %q for %s, got %v", expect, args[0], err)
		}
	}
	for _, path := range []string{"/open-web/web/clm/info", "/open-apis/", "https://example.org/open-apis/x",
		"/open-apis/x?query=1", "/open-apis/x#frag", "/open-apis/../x", "/open-apis/x//y", "/open-apis/x;y",
		"/open-apis/%252e%252e/x", "/open-apis/x%2fy", "/open-apis/x%5cy", "/open-apis/x%00y"} {
		reject("path", "GET", path)
	}
	reject("method", "CONNECT", "/open-apis/foo")
	reject("only supports --as user", "GET", "/open-apis/foo", "--as", "app")
	reject("only supports --as user", "POST", "/open-apis/contract/v1/mcp/search", "--as", "app")
	for _, h := range []string{"Authorization", "proxy-authorization", "Cookie", "Host", "Z-Tenant-Id", "Z-User-Id", "Z-Employee-Id",
		"X-Gate-Auth", "SourceType", "X-Forwarded-For", "X-Qfei-Identity", "x_QfEi_User_id", "X-Qfei-Cooperation-Record-Cursor-Context",
		"X-User-Id", "X-Tenant-ID", "userId", "tenant_id", "X-Log-Id", "Traceparent", "X-HTTP-Method-Override"} {
		reject("managed by contract-cli", "GET", "/open-apis/foo", "--header", h+": sensitive-value")
	}
	reject("invalid --header", "GET", "/open-apis/foo", "--header", "X-Example: a\r\nCookie: sensitive-value")
}

func TestAPICallRedirectPolicy(t *testing.T) {
	const api = "/open-apis/example/v1/"
	const web = "/open-web/web/example/"
	for _, tc := range []struct {
		name, method, channel, target string
		status                        int
		follow                        bool
	}{
		{"POST must not turn into GET", "POST", "open-api", web + "next", 302, false},
		{"POST body cannot cross channels", "POST", "open-api", web + "next", 307, false},
		{"POST cannot replay within channel", "POST", "open-api", api + "next", 308, false},
		{"Web write cannot replay", "PUT", "web", web + "next", 307, false},
		{"PATCH cannot redirect", "PATCH", "open-api", api + "next", 303, false},
		{"DELETE cannot redirect", "DELETE", "web", web + "next", 301, false},
		{"GET cannot switch to web", "GET", "open-api", web + "next", 302, false},
		{"HEAD cannot switch to API", "HEAD", "web", api + "next", 308, false},
		{"unsafe redirect path", "GET", "open-api", api + "%252e%252e/next", 302, false},
		{"other origin", "GET", "open-api", "https://example.org" + api + "next", 302, false},
		{"same channel GET", "GET", "open-api", api + "next?page=2", 302, true},
		{"same channel HEAD", "HEAD", "web", web + "next", 307, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := api + "start"
			if tc.channel == "web" {
				start = web + "start"
			}
			var trace string
			calls := 0
			app, out := genericAPIApp(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					trace = r.Header.Get("X-Log-Id")
					return &http.Response{StatusCode: tc.status, Request: r, Body: http.NoBody,
						Header: http.Header{"Location": {tc.target}}}, nil
				}
				if !tc.follow || r.Method != tc.method || r.URL.RequestURI() != tc.target {
					t.Fatalf("unexpected follow-up request: %s %s", r.Method, r.URL)
				}
				return jsonResponse(`{"code":0}`), nil
			})
			args := []string{"api", "call", "--channel", tc.channel, tc.method, start}
			if tc.method == "POST" {
				args = append(args, "--data", `{"example":1}`)
			}
			err := app.Run(context.Background(), args)
			if tc.follow {
				if err != nil || calls != 2 {
					t.Fatalf("expected safe redirect, calls=%d err=%v", calls, err)
				}
				return
			}
			var status *openplatform.HTTPStatusError
			if calls != 1 || out.Len() != 0 || !errors.As(err, &status) || status.StatusCode != tc.status ||
				trace == "" || !strings.Contains(err.Error(), "trace_id="+trace) {
				t.Fatalf("expected original redirect and trace, calls=%d output=%s err=%v", calls, out, err)
			}
		})
	}
}

func TestOpenAPICallPreservesHTTPErrorAndDoesNotRetryPost(t *testing.T) {
	for _, status := range []int{400, 401, 403, 503, 0} {
		calls := 0
		var trace string
		app, _ := genericAPIApp(t, func(r *http.Request) (*http.Response, error) {
			calls++
			trace = r.Header.Get("X-Log-Id")
			if status == 0 {
				return nil, context.DeadlineExceeded
			}
			resp := jsonResponse(`{"code":110001,"msg":"fixture-denied"}`)
			resp.StatusCode = status
			return resp, nil
		})
		err := app.Run(context.Background(), []string{"api", "call", "--channel", "open-api", "POST", "/open-apis/unknown/v1/search"})
		if calls != 1 || trace == "" || err == nil || !strings.Contains(err.Error(), "trace_id="+trace) ||
			(status != 0 && !strings.Contains(err.Error(), "fixture-denied")) {
			t.Fatalf("status=%d calls=%d err=%v", status, calls, err)
		}
	}
}
