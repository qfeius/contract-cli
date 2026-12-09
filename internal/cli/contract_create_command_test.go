package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"cn.qfei/contract-cli/internal/cli"
	"cn.qfei/contract-cli/internal/config"
)

/*
TestContractCreateSubmitsMainAndCauseFilesTogether 验证草稿、协商两种状态下的主文件和附件在同一次请求内提交。
入参 t（*testing.T）为测试上下文；无返回值，覆盖双身份、两种 JSON 输入、附件边界及显式参数覆盖。
*/
func TestContractCreateSubmitsMainAndCauseFilesTogether(t *testing.T) {
	t.Parallel()
	// 30 个附件是允许的边界；使用不同 ID 检查列表未被截断、去重或重排。
	fileIDs := make([]string, 30)
	for index := range fileIDs {
		fileIDs[index] = fmt.Sprintf("file_%02d", index)
	}
	maxFiles, err := json.Marshal(fileIDs)
	if err != nil {
		t.Fatal(err)
	}
	for _, identity := range []string{"user", "app"} {
		for _, status := range []string{"0", "30"} {
			for _, inputFlag := range []string{"--data", "--input-file"} {
				for _, tc := range []struct {
					name      string
					inputList string
					wantList  string
					flags     []string
					wantText  string
				}{
					{name: "omitted attachments"},
					{name: "empty attachments", inputList: `[]`, wantList: `[]`},
					{name: "two attachments", inputList: `["file_scope","file_quote"]`, wantList: `["file_scope","file_quote"]`},
					{name: "thirty attachments", inputList: string(maxFiles), wantList: string(maxFiles)},
					{name: "file flags", wantText: "file_flag_main", wantList: `["file_scope","file_quote"]`, flags: []string{"--text-file-id", "file_flag_main", "--contract-cause-file-id-list", `["file_scope","file_quote"]`}},
					{name: "flags override body", inputList: `["file_old"]`, wantText: "file_flag_main", wantList: `["file_scope","file_quote"]`, flags: []string{"--text-file-id=file_flag_main", `--contract-cause-file-id-list=["file_scope","file_quote"]`}},
					{name: "explicit empty list overrides body", inputList: `["file_old"]`, wantList: `[]`, flags: []string{"--contract-cause-file-id-list", `[]`}},
					{name: "main flag preserves body attachments", inputList: `["file_scope"]`, wantList: `["file_scope"]`, wantText: "file_flag_main", flags: []string{"--text-file-id", "file_flag_main"}},
				} {
					t.Run(identity+"/"+status+"/"+inputFlag+"/"+tc.name, func(t *testing.T) {
						base := fmt.Sprintf(`{"contract_name":"采购合同","create_user_id":"ou_creator","contract_status_code":"%s","text_file_id":"file_main","attachment_file_id_list":["file_other"],"amount":9007199254740993`, status)
						input, want := base, base
						if tc.inputList != "" {
							input += `,"contract_cause_file_id_list":` + tc.inputList
						}
						if tc.wantList != "" {
							want += `,"contract_cause_file_id_list":` + tc.wantList
						}
						if tc.wantText != "" {
							want = strings.Replace(want, `"file_main"`, `"`+tc.wantText+`"`, 1)
						}
						calls := 0
						app := newJSONNumberInputTestApp(t, func(req *http.Request) (*http.Response, error) {
							calls++
							wantPath := "/open-apis/contract/v1/contracts"
							if identity == "user" {
								wantPath = "/open-apis/contract/v1/mcp/contracts"
							}
							if req.Method != http.MethodPost || req.URL.Path != wantPath {
								t.Fatalf("route = %s %s, want POST %s", req.Method, req.URL.Path, wantPath)
							}
							if req.Header.Get("Authorization") != "Bearer "+identity+"-token" {
								t.Fatal("file flags changed the requested identity")
							}
							assertJSONNumberRequestBody(t, req, want+`}`)
							return jsonResponse(`{"code":0,"data":{"contract_id":"created"}}`), nil
						})
						args := []string{"contract", "create", "--profile", "contract", "--as", identity}
						args = append(args, jsonNumberInputArgs(t, inputFlag, input+`}`)...)
						args = append(args, tc.flags...)
						if err := app.Run(context.Background(), args); err != nil {
							t.Fatalf("Run() error = %v", err)
						}
						if calls != 1 {
							t.Fatalf("create sent %d HTTP requests, want 1", calls)
						}
					})
				}
			}
		}
	}
}

/*
TestContractCreateRejectsInvalidAttachmentsBeforeHTTP 验证非法附件参数在发起创建前被拒绝。
入参 t（*testing.T）为测试上下文；无返回值，覆盖 JSON body 和命令参数中的类型、数量及空 ID。
*/
func TestContractCreateRejectsInvalidAttachmentsBeforeHTTP(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		list    string
		wantErr string
	}{
		{"thirty one attachments", `[` + strings.TrimSuffix(strings.Repeat(`"file_id",`, 31), ",") + `]`, "at most 30"},
		{"null list", `null`, "JSON array"},
		{"string list", `"file_id"`, "JSON array"},
		{"object list", `{"file_id":"file_id"}`, "JSON array"},
		{"numeric list", `123`, "JSON array"},
		{"numeric ID", `["file_scope",123]`, "[1]"},
		{"null ID", `[null]`, "[0]"},
		{"empty ID", `[""]`, "[0]"},
		{"blank ID", `["  "]`, "[0]"},
	} {
		for _, identity := range []string{"user", "app"} {
			for _, source := range []string{"--data", "--input-file", "flag"} {
				t.Run(tc.name+"/"+identity+"/"+source, func(t *testing.T) {
					calls := 0
					app := newJSONNumberInputTestApp(t, func(*http.Request) (*http.Response, error) {
						calls++
						return jsonResponse(`{"code":0}`), nil
					})
					args := []string{"contract", "create", "--profile", "contract", "--as", identity}
					body := `{"text_file_id":"file_main"`
					if source == "flag" {
						args = append(args, "--data", body+`}`, "--contract-cause-file-id-list", tc.list)
					} else {
						body += `,"contract_cause_file_id_list":` + tc.list + `}`
						args = append(args, jsonNumberInputArgs(t, source, body)...)
					}
					if err := app.Run(context.Background(), args); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
						t.Fatalf("Run() error = %v, want %q", err, tc.wantErr)
					}
					if calls != 0 {
						t.Fatalf("invalid attachments sent %d requests", calls)
					}
				})
			}
		}
	}
	for _, flags := range [][]string{
		{"--text-file-id", " "},
		{"--text-file-id="},
		{"--contract-cause-file-id-list", `["file_scope"`},
		{"--contract-cause-file-id-list", `[] []`},
	} {
		t.Run(strings.Join(flags, " "), func(t *testing.T) {
			app := newJSONNumberInputTestApp(t, func(*http.Request) (*http.Response, error) {
				t.Fatal("invalid file flag sent a request")
				return nil, nil
			})
			args := append([]string{"contract", "create", "--profile", "contract", "--data", `{}`}, flags...)
			flagName, _, _ := strings.Cut(flags[0], "=")
			if err := app.Run(context.Background(), args); err == nil || !strings.Contains(err.Error(), flagName) {
				t.Fatalf("unexpected invalid flag error: %v", err)
			}
		})
	}
}

/*
TestContractCreatePreservesBusinessFailureWithoutDroppingAttachments 验证服务端拒绝后保留原因并以错误退出。
入参 t（*testing.T）为测试上下文；无返回值，覆盖双身份及 JSON/YAML/raw 输出，确保不降级重试创建。
*/
func TestContractCreatePreservesBusinessFailureWithoutDroppingAttachments(t *testing.T) {
	t.Parallel()
	for _, identity := range []string{"user", "app"} {
		for _, format := range []string{"json", "yaml", "raw"} {
			for _, reason := range []string{"租户未开放随主合同提交附件", "附件文件引用无效", "合同附件格式不符", "附件超过200MB", "无附件写入权限"} {
				t.Run(identity+"/"+format+"/"+reason, func(t *testing.T) {
					store := config.NewStore(t.TempDir())
					if err := store.UpsertProfile(uploadProfile(config.IdentityUser), true); err != nil {
						t.Fatal(err)
					}
					stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
					calls := 0
					body := `{"text_file_id":"file_main","contract_cause_file_id_list":["file_scope","file_quote"]}`
					app := cli.New(cli.Options{
						Store: store, Stdout: stdout, Stderr: stderr,
						HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
							calls++
							assertJSONNumberRequestBody(t, req, body)
							return jsonResponse(`{"code":100000,"success":false,"msg":"` + reason + `","data":null}`), nil
						})},
					})
					args := []string{"contract", "create", "--profile", "contract", "--as", identity, "--data", body}
					if format == "raw" {
						args = append(args, "--raw")
					} else {
						args = append(args, "--output", format)
					}
					err := app.Run(context.Background(), args)
					if err == nil || !strings.Contains(err.Error(), "100000") {
						t.Fatalf("Run() error = %v, want business failure", err)
					}
					if calls != 1 {
						t.Fatalf("rejected create sent %d requests, want 1", calls)
					}
					if !strings.Contains(stdout.String(), reason) {
						t.Fatalf("server rejection reason was lost: %s", stdout.String())
					}
					if strings.Contains(stderr.String()+err.Error(), reason) {
						t.Fatal("server detail should remain in response output")
					}
				})
			}
		}
	}
}
