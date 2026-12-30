# Contract CLI 发布流程

正式发布和预发布统一由 `.github/workflows/release.yml` 执行。本地不再上传 GitHub Release 或执行 npm 发布。

## 本地准备

1. 在开发分支完成修改，运行 `make release-check` 和 `golangci-lint run --enable=exhaustive ./...`。
2. 向 GitHub `qfeius/contract-cli` 的 `release` 分支提交 PR，等待 Linux 和 Windows 检查全部成功再合并。合并后不用再等分支流水线。
3. 在该 PR 合入 `release` 后的提交上创建并推送新版本标签，例如 `v1.10.0`、`v1.10.0-beta.1` 或 `v1.10.0-rc.1`。不要在开发分支的提交上打标签。

也可在 GitHub Release 页面选择 `release` 的目标提交，创建新的版本 Tag 并发布 Release；新 Tag 的 push 会触发 Actions。提前存在的可修改 Release 由 GoReleaser 复用并上传附件，不需要先删除空 Release。对已有 Tag 单独发布 Release 不会产生新的 Tag push。

`make release-assets`、`scripts/build-test-package.sh` 和本地验证包构建能力继续保留，它们不发布正式版本。

## Actions 检查与发布

- 仅目标为 `release` 的 PR 自动运行 Linux 全量测试、安装/打包检查和固定版本 lint，以及 Windows 无弹窗安全回归、特殊字符路径解压和 npm 安装检查。普通分支 push 不触发此工作流。
- 涉及 macOS 宿主签名、输入管道或安装行为时，给目标为 `release` 的 PR 添加 `ci:macos` 标签（首次使用时创建）。独立的 `macos.yml` 只在加标签时运行测试和 lint；有新提交时可移除后重新添加。它不参与发布来源校验，也不改变六平台打包。
- 主仓库推送 `v*` 标签直接进入 `publish`，不重跑测试或 lint。发布前校验版本、提交属于 `release` 历史、提交是合入该分支的 PR 结果、该 PR 最终开发提交对应的最近一次 `release.yml` PR 检查成功。
- 来源校验只读 GitHub PR 和 Actions 记录。直接推送的提交、未通过检查的 PR 或无法核实记录时停止，不上传产物。若 GitHub 查询临时失败，确认尚未上传后可重跑原任务。建议仅将 Linux 和 Windows 两项检查设为 `release` 分支的必需检查；分支保护由仓库管理员单独配置。
- 标签严格采用 `v` 前缀的语义版本；正式版本发布到 npm `latest`，所有合法预发布版本发布到 `beta`，GitHub Release 同时标记 prerelease。
- 从标签推导版本号并更新暂存包元信息，不依赖源码 package.json 的开发版本号。
- 恢复旧版 Tag 发布顺序：先由 GoReleaser 构建并发布 GitHub Release，再准备 npm 包、执行六平台资产构建并发布 npm；GoReleaser 在修改 package.json 前运行。
- GoReleaser 固定为上一次成功发布使用的 v2.20.1，保留已有 Release 说明，不覆盖同名附件；不可修改的 Release 或附件冲突仍会报错，npm 不会继续发布。
- 发布权限仅授予 publish job，PR 检查没有发布权限。
- 部分发布失败应先核对 GitHub 附件及 npm 状态，不盲目重跑覆盖，也不移动已有标签。旧 Tag 的失败任务重跑仍使用旧提交中的 workflow；修复合入 release 不会自动更新旧任务。

## 验证边界

安装测试自行隔离 HOME、CODEX_HOME、CONTRACT_CLI_CONFIG_DIR，不修改真实用户 Skill 或登录配置。
本地检查通过不代表远端 Actions 已运行；真正发布以 Actions 结果、GitHub 附件和 npm dist-tag 为准。
