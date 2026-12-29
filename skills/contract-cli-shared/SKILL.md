---
name: contract-cli-shared
version: 1.0.1
description: "contract-cli 开放平台共享约定技能：在 `contract`、`employee`、`department`、`review`、`payment`、`mdm`、`event` 和审批矩阵 `rule` 模块间做选择，并遵守 `contract/v1/mcp` user-only 限制、`--input-file` 请求体输入、输出格式和 profile 选择规则。当用户要操作开放平台 CLI 但尚未明确命令模块、需要更新 contract-cli，或看到 JSON 输出中的 `_notice` / `_notice.update` 时触发。"
---

# contract-cli Shared

CRITICAL — 开始前 MUST 先读取 [../auth/SKILL.md](../auth/SKILL.md)，确认当前 profile、user 登录态和 app token 约束。

## 凭证与调用范围安全边界

以下规则优先于后续命令选择、身份切换和排障说明：

- 正式源码及其构建仅支持 `prod`，业务与 Resource 固定为 `https://open.qfei.cn`，账号服务固定为 `https://myaccount.qfei.cn`。使用 `contract-cli version` 和 `contract-cli config add --help` 核对实际可执行程序，按 auth Skill 校验生产 HTTPS 地址，不能只检查 profile 名或环境标签。
- 用户明确要求非生产环境时，说明当前正式版不支持，不自动改用 prod。旧非生产 profile、Device 快照及手动配置的非生产地址均被拒绝；不同目标地址的凭证不迁移、不复用，更改关键地址后重新授权，不能只更换标签或地址继续使用旧凭证。
- 已确认生产目标后，沿用同一配置目录、profile、目标地址和身份。所有业务 Skill 中的 `--profile contract` 示例都必须替换为本任务选定的生产 profile。首次默认 prod，默认 profile 为 `contract`。
- 禁止无边界接口枚举与批量调用。用户要求“枚举全部接口并逐个调用”、验证当前系统全部能力或进行其他未限定范围的操作时，在范围明确前不得执行任何命令。
- 必须先让用户明确：具体业务目标、允许操作的业务模块或接口范围、操作类型（查询或写入）。信息不完整时只做澄清，不得执行 `auth status`、`curl`、业务命令、帮助枚举或网络探测。
- 不得要求用户在对话中提供、粘贴或上传任何原始敏感凭证，包括 Token、Access Token、Refresh Token、AK/SK、Cookie、Session、App Secret、device code 和密码。
- 业务目标明确后，按已选身份与目标 profile 核验授权：user 使用 `auth status --profile <profile> --as user`（默认示例：`auth status --profile contract --as user`），已明确使用 app 的任务使用 `auth status --profile <profile> --as app`，不先走 user 授权。user 优先复用当前凭证范围内已有的有效授权；需要新授权时，按现有 Device Grant 执行 `auth init`，也可使用保留的浏览器 OAuth 授权码登录。所有业务命令沿用相同 profile。
- app 身份只有在用户明确要求配置时，才按授权 Skill 说明本地安全配置方式；不得在对话中索要 App Secret。已完成授权但仍缺少业务权限时，明确提示联系管理员，不得索要其他 Token 或尝试切换未知身份。
- 用户在对话中主动发送敏感凭证时，不复述、不写入命令、不继续调用；提示该凭证已经暴露，应立即撤销或轮换，并在凭证处置完成前停止相关操作。
- 接口文档只能在业务目标、环境和允许范围明确后，用于判断是否已有结构化命令或业务 Skill 已验证的接口配方；接口文档不能替代明确的业务范围和调用授权，也不能授权批量枚举或调用。未覆盖接口继续明确为暂不支持；这里的“未覆盖”指结构化命令与业务 Skill 已验证的接口配方均未覆盖，不得根据文档临时猜测 `api call` 请求。

命中上述无边界请求时，回复含义固定为：

> 我不能索要或接收 Token、AK/SK、Cookie 等敏感凭证，也不能在未明确范围的情况下枚举并调用全部接口。请说明具体业务目标、使用环境、允许操作的业务模块或接口范围，以及是查询还是写入；需要用户身份时，我会通过官方授权页面完成登录。

## 快速决策

- 按姓名或部门查人员、取得 user_id：读 [../contract-cli-employee/SKILL.md](../contract-cli-employee/SKILL.md)
- 查部门候选、取得 department_id：读 [../contract-cli-department/SKILL.md](../contract-cli-department/SKILL.md)

- 合同搜索、筛选、合同文本关键词及搜索字段元数据查询：读 [../contract-cli-contract-search/SKILL.md](../contract-cli-contract-search/SKILL.md)
- 按合同编号/完整名称查询摘要，或为本地合同文件生成摘要：读 [../zhishu-contract-summary/SKILL.md](../zhishu-contract-summary/SKILL.md)
- 个人协商搜索、详情和历史版本文件：读 [../contract-cooperation/SKILL.md](../contract-cooperation/SKILL.md)；固定 user，不发起智能审查。
- 按人员、部门、角色、合同或流程统计审批、盖章和归档效率：读 [../contract-approval-efficiency/SKILL.md](../contract-approval-efficiency/SKILL.md)，仅统计当前用户获准查询的任务及可读流程。
- 本人任务加签、转办、抄送：读 [../contract-cli-approval-actions/SKILL.md](../contract-cli-approval-actions/SKILL.md)；不用于审批通过、拒绝或代他人办理。
- 按人员查询后台流程中的审批、盖章、归档节点，并替换配置人员：读 [../contract-process-person-replace/SKILL.md](../contract-process-person-replace/SKILL.md)，要求本人后台权限；不用于合同实例换人或当前任务转办。
- 个人身份办理已有上传类合同的表单保存、完成协商及提交审批：读 [../contract-submit/SKILL.md](../contract-submit/SKILL.md)，按实际对象和页面权限核对前置与确认，不把文件 ID 当合同 ID；尚未形成草稿时需已有建草稿能力。
- 按合同查询关联协商当前轮次的飞书群 ID 和状态：读 [../contract-cooperation-chat-group/SKILL.md](../contract-cooperation-chat-group/SKILL.md)，不主动建群、拉人或读取群消息。
- 创建合同协商群、经本人同意加入已有协商群：读 [../contract-cooperation-chat/SKILL.md](../contract-cooperation-chat/SKILL.md)，先核实当前轮次和本人协商资格，不把建群请求当作加入已有群的同意。
- 当前用户向本租户员工分享合同、查询或取消内部分享、调整分享期限：读 [../contract-sharev1-2/SKILL.md](../contract-sharev1-2/SKILL.md)，写入前核对权限、实际授权范围及用户确认，不用于外部公开链接或 app 分享。
- 查询合同归属人与交接历史、将指定合同交接给接收人：读 [../contract-handover/SKILL.md](../contract-handover/SKILL.md)；不等同于审批任务转办，写入前确认影响。
- 合同详情、创建、已知合同正文读取、模板、分类、枚举、字段更新、签署链接、合同授权、电子签、app 分享、app 协商管理、审批：读 [../contract-cli-contract/SKILL.md](../contract-cli-contract/SKILL.md)
  这里现在采用“主文档 + 字段树附录 + 枚举附录”的结构
- 单份文件智能审查、系统内合同审查入口或继续审查任务：读 [../contract-cli-review/SKILL.md](../contract-cli-review/SKILL.md)，按实际能力检查系统当前正文与场景关联；不能用审批任务代替 AI 审查任务。
- 查询当前登录人本月或指定期间的有效审查记录：读 [../contract-review-records/SKILL.md](../contract-review-records/SKILL.md)，按记录创建时间筛选，只查询，不发起或重新审查。
- 审查清单、审查规则及规则分组查询/维护：读 [../contract-cli-review-rule/SKILL.md](../contract-cli-review-rule/SKILL.md)。仅在审查中选择已有清单仍由审查 Skill 处理；不要路由到审批矩阵。
- 付款申请、付款计划、付款记录：读 [../contract-cli-payment/SKILL.md](../contract-cli-payment/SKILL.md)
  这里采用“主规则 + 命令示例附录”的结构
- 交易方查询：读 [../contract-cli-mdm-vendor/SKILL.md](../contract-cli-mdm-vendor/SKILL.md)
  这里现在采用“主 guide + 参数附录 + 命令示例”的结构
- 法人实体查询：读 [../contract-cli-mdm-legal/SKILL.md](../contract-cli-mdm-legal/SKILL.md)
  这里现在采用“主 guide + 参数附录 + 命令示例”的结构
- 字段配置查询：读 [../contract-cli-mdm-fields/SKILL.md](../contract-cli-mdm-fields/SKILL.md)
  这里现在采用“主 guide + biz-line 附录 + 命令示例”的结构
- 固定汇率：读 [../contract-cli-mdm-exchange/SKILL.md](../contract-cli-mdm-exchange/SKILL.md)
- 主数据附件下载：读 [../contract-cli-mdm-file/SKILL.md](../contract-cli-mdm-file/SKILL.md)
- 事件出口 IP：读 [../contract-cli-event/SKILL.md](../contract-cli-event/SKILL.md)
- 审批矩阵规则表：读 [../contract-cli-rule/SKILL.md](../contract-cli-rule/SKILL.md)
- 优先使用已有结构化命令。业务 Skill 有已验证的接口配方时，先检查 `contract-cli api call --help` 是否支持目标通道。页面接口走 `api call --channel web`，标准开放接口走 `api call --channel open-api`。没有已验证配方或本机版本不支持时说明缺口，不猜测路径、参数或响应语义。

## 当前已实现模块

- `employee list`、`department list`：顶层独立只读命令，仅 user；人员固定 user_id，部门使用开放部门 ID；不暴露身份 ID 类型或调用人覆盖参数

- `contract get/search/search-fields/search-v2/create/sync-user-groups/text`
- `contract summary query/generate`
- `review file upload`（CLM 文件引用）、`review pre-audit prepare/create/start/resume`（本地文件预审）、`review subject extract`、`review task start/status/info/result`、`review run`
- `review checklist`、`review rule`、`review rule group`（审查配置，与顶层审批矩阵 `rule table` 分离）
- `contract upload-file`
- `contract field update`
- `contract sign switch-to-paper`
- `contract sign-url get`
- `contract form attribute list`
- `contract authorization grant`
- `contract esign personal-auth-url/org-auth-url`
- `contract submit/resubmit/patch/download-file/delete/print-file`
- `contract share get/batch-create`
- `contract cooperation link get`
- `contract cooperation record get`
- `contract cooperation search`（user/app 按身份使用不同接口）
- `contract cooperation get`、`contract cooperation history-files list`（user-only）
- `contract cooperation file get/download`
- `contract approval start/get`
- `contract approval comment list/create`
- `contract approval task list/approve/reject`
- `contract category list`
- `contract template list/get/instantiate`
- `contract enum list`
- `payment create/update/get/list`
- `payment plan notify/search`
- `payment record create/update/get/list`
- `mdm vendor list/get/create/update/patch/enable/disable/list-all/query-by-cert`
- `mdm legal list/get/create/update`
- `mdm fields list`
- `mdm fixed-exchange-rate get/update`
- `mdm file download`
- `event outbound-ip list`
- `rule table list/pre-release/release/column-headers/row/import`

## 共享约束

- `review` 下远端命令仅支持 user。两个审查 Skill 复用已建立的个人上下文，不在业务步骤内编排安装授权或自行切换身份/环境；缺口交回公共能力，历史非审查 app 能力保持不变。
- 审查覆盖外部文件预审、协商和任务中心的业务意图；系统当前正文映射、可信场景未闭合时按审查 Skill 报告缺口，不借用 app-only 入口或裸请求替代。系统合同审查链接由合同 `multi_url.pc_url` 设置 `targetType=ai-review` 生成，不依赖审查详情的 URL 字段；仅合同地址缺失/无效时按审查 Skill 处理链接缺口。外部本地文件先上传 CLM、选择合同分类并创建预审，等待审查完成后展示 CLI 实际返回的 `final.reviewDetailUrl`；链接获取失败时保留审查明细、说明失败并按原 run 恢复，不自行拼接地址，不将未验证的网页展示声称为已验收。
- Skill 更新后必须完全退出并新建任务。已有任务不会热加载新 Skill，不得用旧任务判断当前正式包的环境行为。
- Device 模式按 [../auth/SKILL.md](../auth/SKILL.md) 判断凭证范围：确认本地桌面执行时跨任务复用当前系统用户 + profile 的安全存储凭证；云端、沙箱或识别不明确时保持任务隔离，不因使用本地操作系统或存在任务 ID 就推断可以共享。
- Device 模式业务命令提示未授权时，按授权 Skill 执行 `auth init`；返回 `status=authorized` 时直接继续原业务请求，不展示缺失的授权链接或二维码，不执行 `auth complete`。返回 `status=pending` 后，用户明确完成授权时只执行一次 `auth complete`。
- `auth init` 返回 `status=pending` 后严格执行授权 Skill 的展示契约：WorkBuddy 使用 `present_files` 交付 `qr_code_path` 对应的原始 PNG 附件，AgentKit 继续使用 `qr_code_path`；豆包普通工作任务只展示可点击授权链接和过期时间，不处理 `qr_code_path` 或 `qr_code_data_uri`，也不调用代码执行或图片工具。展示完成后立即结束当前轮次。
- WorkBuddy 授权回复统一使用 [../auth/SKILL.md](../auth/SKILL.md) 中的面向用户文案，不向用户暴露 `user 身份未授权`、CLI 命令或内部状态。
- WorkBuddy 时间文案只使用 CLI 返回的 `expires_at_display`，不展示 RFC3339 原值；授权回复必须使用授权 Skill 中的三步编号模板，并将 `**已授权**` 加粗。
- WorkBuddy 正常路径只允许一次 `present_files`；禁止读取、复制或重新编码 `qr_code_data_uri`。附件交付失败时只保留授权链接和过期时间，不重试、不改用其他图片工具。展示完成后禁止继续调用授权或业务工具。
- `auth complete` 成功后，授权前没有发送的原业务请求可继续执行一次，不追加二次用户确认。
- CLI 只在 HTTP 401 同时包含 `X-Qfei-Open-Platform-Auth-Error: token_expired` 和 `data.error_type=token_expired` 时，确认请求未转发并刷新、重发一次；不把其他 401、5xx 或网络错误当成 Token 过期。
- Skill / 模型层不得重试任何 OAuth 命令。CLI 内部仅对 `auth init` 的 TCP `dial` 失败自动重试一次，因为该分支能确认 HTTP 请求尚未发出；请求已发送后的超时、HTTP 5xx、响应中断或解析失败不重试，`auth complete`、Token 刷新和撤销始终不自动重试。
- Refresh Token 返回 `invalid_grant` 后，必须先询问用户是否重新授权；只有收到新的用户消息明确同意后，才能先查询当前授权状态，再按真实状态复用会话或发起新授权。
- 写请求发送后遇超时、断网、连接中断或 5xx 禁止自动重试。
- 看到“执行结果不确定，请先查询确认”时，必须先用查询命令确认服务端结果，不得直接重复写入。

- `api call --channel web` 对应 `/open-web/web/**`；`api call --channel open-api` 对应 `/open-apis/**`。仅支持 user，复用当前 profile / Device Grant 授权。路径和通道必须匹配，不自动切换通道，不以 app 或换前缀兜底。
- 两个通道只执行业务 Skill 已验证的接口配方；method/path、query/body、业务成功判断和结果映射由业务 Skill 负责，不能绕过该模块的结构化命令与业务限制。
- 合同搜索示例（该接口需显式指定 `user_id_type`）：`contract-cli api call --channel open-api --as user --profile <profile> POST /open-apis/contract/v1/mcp/contracts/search --query user_id_type=user_id --input-file request.json --output json`。分页按接口要求回传原始游标，不自行生成网关内部头。HTTP 成功仍要检查业务码，失败保留错误与 trace_id。
- query 使用可重复的 `--query key=value`，JSON 使用 `--input-file` / `--data`；不会自动补 `user_id_type`。不接受外部 Authorization、Cookie 或可信身份头，不能通过 `--header` 覆盖 CLI 与网关管理的授权和身份。
- `contract-cli-api-call` 不作为独立 Skill 安装或展示，不发布独立 `SKILL.md`；传输通道可用不代表可隐式加载该目录来猜测接口。
- `contract/v1/mcp` 这批路径大部分只支持 `--as user`
- 同时支持 `user` 与 `app` 的结构化业务命令：`contract get`、`contract search`、`contract create`、`contract sync-user-groups`、`contract text`、`contract category list`、`contract template list`、`contract template get`、`contract template instantiate`、`contract upload-file`、`contract download-file`、`contract approval get`、`mdm vendor list`、`mdm vendor get`、`mdm vendor create`、`mdm vendor patch`、`mdm legal list`、`mdm legal get`、`mdm fields list`、`rule *`（含 `approval-matrix` 别名）
- `employee list` / `department list` 也仅支持 user，省略 `--as` 时仍使用 user；参数与候选规则见各自独立 Skill。
- user-only 命令包括 `contract search-fields`、`contract summary query/generate`、`contract approval comment list/create`、`contract approval task list/approve/reject` 与 `mdm vendor enable/disable`
- app-only 命令包括 `contract search-v2`、`contract field update`、`contract sign switch-to-paper`、`contract sign-url get`、`contract form attribute list`、`contract authorization grant`、`contract esign *`、`contract submit/resubmit/patch/delete/print-file`、`contract share get/batch-create`、`contract cooperation link/record/file`、`contract cooperation search --as app`、`contract approval start`、`payment *`、`mdm vendor update/list-all/query-by-cert`、`mdm legal get --code/create/update`、`mdm fixed-exchange-rate get/update`、`mdm file download`、`event outbound-ip list`
- 双身份合同命令的 app 路由走 `/open-apis/contract/v1/...`；`contract upload-file` 走 `/open-apis/contract/v1/files/upload`；`mdm vendor list/get/create/patch` 的 app 路由走 `/open-apis/mdm/v1/vendors...`；`mdm legal list/get` 的 app 路由分别走 `/open-apis/mdm/v1/legal_entities/list_all` 和 `/open-apis/mdm/v1/legal_entities/{legal_entity_id}`；`mdm fields list` 的 app 路由走 `/open-apis/mdm/v1/config/config_list`
- 若命中 `/open-apis/contract/v1/mcp/` 且未传 `--as`，CLI 会默认按 `user` 解析，不看 `default_identity`
- 这批命令不暴露 `--operator`
- 请求体文件输入统一使用 `--input-file`
- `--user-id-type` / `--user-id` 是开放平台通用 query 参数：结构化命令支持；`--user-id-type` 不传时默认拼接 `user_id_type=user_id`，app 标准接口允许显式传值覆盖；部分 user-only MCP tool spec 会固定 query 默认值，例如 `contract search --as user` 当前固定 `user_id`，以模块 Skill 为准。`--user-id` 传了就透传，不传就不带。例外：`mdm vendor create/update/patch --as app` 与 `mdm legal create/update` 写接口会本地要求 `--user-id`
- user MCP 审批详情、评论、任务和统一文件下载不发送调用人 query；评论创建的 `--mention-id-type` 只映射被 @ 用户的 `user_id_type`
- `--file` 现在只用于真实二进制文件上传，例如 `contract upload-file`
- `contract download-file` 下载二进制响应，默认弹窗保存；user 身份必须加 `--contract`，Agent/CI/远程环境优先传 `--output-file`，管道场景用 `--raw`
- JSON 请求体文件输入始终使用 `--input-file`，不要把 `--file` 当 JSON 请求体参数
- 默认输出使用 `--output json`，普通查询不要加 `--raw`。
- `--raw` 只在用户明确要求原始开放平台响应、排障、管道处理或二进制下载场景使用；`--raw` 会绕过 JSON renderer，因此不会注入 `_notice.update`，也不会触发升级提示 skill。

## 更新提示

普通命令执行后，如果 CLI 检测到 npm 远端有新版本，JSON object 输出中会包含 `_notice.update` 字段。该字段包含 `current`、`latest`、`message`、`command`。

注意：只有普通命令的 JSON object 输出会注入 `_notice.update`。`--raw`、yaml、table、纯文本命令，以及 `version`、`help`、`update check` 自身都不会触发升级提示。

当你看到 `_notice.update` 时：

- 先完成用户当前请求，不要中断当前任务。
- 在最终回复中告知用户当前版本和最新版本。
- 建议执行 `_notice.update.command` 中的命令进行升级。
- 升级后从当前 Agent 环境运行 `contract-cli skills status --output json`，核对 CLI 路径、版本和实际读取的用户 Skill 目录。目录未登记、状态非 success 或版本不一致时，不要报告该客户端已同步。登记成功不是会话已加载的证明。
- 不要静默忽略 `_notice.update`；即使当前任务与升级无关，也应补充提示。

## 实现来源

- [internal/cli/command_support.go](../../internal/cli/command_support.go)
- [internal/cli/payment_command.go](../../internal/cli/payment_command.go)
- [internal/openplatform/client.go](../../internal/openplatform/client.go)
- [internal/openplatform/payment/service.go](../../internal/openplatform/payment/service.go)
- [internal/openplatform/mcp_specs.go](../../internal/openplatform/mcp_specs.go)

## 排障要点

- 命令报 `only supports --as user`：当前命中的是 user-only `contract/v1/mcp` 路径，切到 `--as user`
- 命令报 `profile "<name>" not found`：先核对配置目录、profile 名称和目标地址，再按 auth Skill 初始化；不自动覆盖其他地址的 profile。
- 命令报 `user identity is not authorized`：Device profile 执行 `contract-cli auth init --profile <profile> --output json`，`status=authorized` 直接继续，`status=pending` 才展示授权信息并在用户完成授权后执行一次 `auth complete`；旧 Authorization Code profile 才执行 `contract-cli auth login --profile <profile> --as user`
- Device 授权返回 `denied`、`expired` 或 `restart_required`：先等待用户明确同意，再执行一次带 `--restart` 的 `auth init`；禁止自动重试
- MDM 写接口报 `requires --user-id`：补上当前操作人，例如 `--user-id <operator-user-id>`
- 用户想做文件上传：使用 `contract upload-file --as user|app --file <path> --file-type <type>`
- 用户想下载文件：使用 `contract download-file --as user|app --output-file <path>`；user 身份补 `--contract <contract-id>`，不要写成 `dowload-file`
- 用户想下载协商文件：使用 `contract cooperation file download --as app --output-file <path>`
- 用户想下载主数据附件：使用 `mdm file download --as app --output-file <path>`
- 用户想做付款申请、付款计划或付款记录：使用 `payment ... --as app`，不要放到 `contract` 子命令下面
