# API Call Guide

本目录只保留通用传输层的维护参考，不是可安装、可隐式触发的独立 Skill。

按业务 Skill 已核实的路径选择通道，先通过 `contract-cli api call --help` 确认当前版本支持：

- 页面接口：`contract-cli api call --channel web` → `/open-web/web/**`。
- 标准接口：`contract-cli api call --channel open-api` → `/open-apis/**`。网关处理授权上下文，不可改写为页面路径。

业务 Skill 必须先给出已验证的 method、path、query/body、响应映射和权限要求。CLI 只复用自身授权并执行 HTTP，不接受外部 Token，也不负责发现或猜测接口。
