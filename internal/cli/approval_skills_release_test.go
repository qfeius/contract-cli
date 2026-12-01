package cli_test

import (
	"io/fs"
	"strings"
	"testing"

	contractskills "cn.qfei/contract-cli/skills"
)

/*
TestApprovalSkillsReleaseEnvironmentGuidance 验证审批 Skill 支持四环境、默认 prod 且固定用户选定配置。
入参 t（*testing.T）为测试上下文；无返回值，断言配套 Skill 不再误拒绝非生产环境。
*/
func TestApprovalSkillsReleaseEnvironmentGuidance(t *testing.T) {
	for _, name := range []string{"contract-approval-efficiency", "contract-cli-approval-actions"} {
		t.Run(name, func(t *testing.T) {
			body, err := fs.ReadFile(contractskills.FS, name+"/SKILL.md")
			if err != nil {
				t.Fatal(err)
			}
			text := string(body)
			if !strings.Contains(text, "支持 `prod`、`dev`、`test`、`blue`") ||
				!strings.Contains(text, "默认使用生产 `contract` profile") ||
				!strings.Contains(text, "用户选定环境的同一配置") {
				t.Error("release Skill must support all environments and preserve the selected profile")
			}
			for _, forbidden := range []string{"仅支持生产", "当前正式版不支持", "不切换到测试或预发环境"} {
				if strings.Contains(text, forbidden) {
					t.Errorf("release Skill still rejects supported environments: %s", forbidden)
				}
			}
		})
	}
}
