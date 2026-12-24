# API Call Rules

`contract-cli api call` 是业务 Skill 的底层传输能力，本目录不发布独立 `SKILL.md`，避免把传输通道误用成接口发现服务。

当前 CLI 边界：

- 必须显式选择 `--channel web`（`/open-web/web/**`）或 `--channel open-api`（`/open-apis/**`），不能换通道重试
- 只使用 user 身份；授权来自 CLI profile / Device Grant
- query 通过可重复的 `--query key=value` 传入，不自动追加开放平台通用 query
- CLI 不设固定 body 大小上限；大请求用 `--input-file`，仍受服务端限制。响应业务语义由上层业务 Skill 判断
- 禁止传入 Authorization、Cookie、租户/用户、网关和来源身份头

接口发现、参数映射、读写确认和业务编排必须留在业务 Skill / Agent 层。
