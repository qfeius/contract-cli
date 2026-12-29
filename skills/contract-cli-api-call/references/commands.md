# API Call Transport Reference

`contract-cli api call` 是业务 Skill 的通用执行通道，不是独立的接口发现 Skill。

业务 Skill 已提供 method、相对路径、query/body 和响应映射后，按接口类型选择一种调用方式：

```bash
contract-cli api call \
  --channel web \
  --profile contract \
  --as user \
  --output json \
  POST /open-web/web/clm/statistic/contractInfoByTradingParty \
  --data '<JSON>'

contract-cli api call --channel open-api --as user --profile contract \
  POST /open-apis/contract/v1/mcp/contracts/search --query user_id_type=user_id \
  --input-file request.json --output json
```

不得根据页面名称猜 path，也不得通过 `--header` 传入授权或可信身份头。
