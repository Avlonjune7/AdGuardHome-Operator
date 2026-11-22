# 运营商 DNS 重写

本说明只覆盖定制版的运营商重写和 IP 库更新，不是整个过滤引擎的完整说明。用户配置入口见[根 README](../../README.md)，前端入口见 [client 文档](../../client/README.md)。

## 规则与选择

[operators.go](operators.go) 定义 `Operator`：空字符串为默认线路，`cmcc`、`unicom`、`chinanet` 分别表示中国移动、中国联通、中国电信，`overseas` 表示海外。`ClientOperator` 根据客户端 IP 查找当前前缀库；跨运营商归属有歧义时不识别。

分类先排除内网与特殊用途地址，再识别唯一运营商。未命中三网且中国集合已经就绪时，不在中国集合中的公网 IP 归为海外；国内其他网络和未知来源仍使用默认。这里的海外是中国地址集合的补集分类，不保证实际物理位置。

特殊地址判断复用 `netutil.IsSpecialPurpose`，并补齐当前依赖遗漏的 AS112、AMT 三个 IPv4 网段和 `3fff::/20` 文档网段。IPv4-mapped IPv6 先还原为 IPv4，再应用同一分类规则。

[rewrites.go](rewrites.go) 的 `LegacyRewrite` 将 `operator` 保存在 YAML 和 JSON 中；规则身份包含域名、答案和运营商。`normalize` 校验运营商、域名与答案。第三方调用方更新或删除规则时必须保留运营商字段，否则可能定位到默认线路。

`findOperatorRewrites` 按域名模式与查询类型选择已启用的运营商规则，命中时替换该模式的默认规则，再沿用 `findRewrites` 的精确域名、通配符和 CNAME 处理。没有适用的运营商规则时保留默认规则；A 与 AAAA 分开匹配。来源 IP 被代理或公共递归 DNS 遮蔽时，识别结果也会受到影响。

[dnsforward/filter.go](../dnsforward/filter.go) 将连接来源地址传入过滤设置，再调用 `DNSFilter.CheckHost`；过滤设置与全局重写开关共同决定是否执行重写。CNAME 后续查找继续使用同一运营商分类。

查询日志由 [home/dns.go](../home/dns.go) 注入 `ClientOperator` 回调，[querylog/json.go](../querylog/json.go) 在输出 JSON 时根据当前运营商库分类，而非在查询发生时固化分类。匿名化改变展示 IP 时省略运营商字段；历史日志的分类可能随库更新变化。

## IP 库与后台更新

`newOperatorDB` 读取数据目录中的 `operators.json` 和 `operator-updates.json`。`startOperatorDB` 在没有快照时尝试下载；默认周期为 24 小时，可设置为 1–720 小时，后台失败后约一小时再试。

`refresh` 从 gaoyifan 的 china-operator-ip 数据源下载三家运营商及 `china46.txt` 中国地址集合，均包含 IPv4/IPv6。每份响应须为 HTTP 200，大小不超过 8 MiB，前缀列表有效且非空；四份列表全部通过后才持久化并切换快照，任一失败都保留旧库。状态记录最多保留 30 次更新历史。目录与文件分别使用 `0700`、`0600` 权限参数创建；实际权限语义随操作系统而异。

中国集合复用现有周期与手动更新，不另设更新任务。旧 `operators.json` 缺少中国集合时仍保留三网分类，其余来源走默认；成功更新后才具备海外分类能力。原有规则无需迁移。

回退到不支持 `overseas` 的旧程序前，先移除海外规则或恢复升级前的规则配置；仅禁用海外规则仍保留旧版本不认识的字段取值。

## API 与验证

[rewritehttp.go](rewritehttp.go) 处理列表、增删改和全局开关，修改后触发配置保存。`GET /control/rewrite/settings` 还返回 `operator_db`；全局开关由 `PUT /control/rewrite/settings/update` 更新。周期调整和立即刷新由 `operators.go` 的独立 handler 处理。

[http.go](http.go) 注册 `POST /control/rewrite/operator/interval`（请求 `interval_hours`，成功返回 204）和 `POST /control/rewrite/operator/refresh`（请求刷新，返回 202）。后者仅表示已通知后台，不代表下载完成；完成状态从设置接口读取。

[OpenAPI](../../openapi/openapi.yaml) 已包含规则的 `operator`，但尚未完整收录 `operator_db` 的 `interval_hours`、`history`、`running` 字段和独立的周期/刷新路由。维护这些接口时同时核对实现与 [client 调用](../../client/src/api/Api.ts)，不能只依据生成的 Schema 推断完整契约。

- [operators_test.go](operators_test.go)：IP 分类、线路选择、刷新失败保留快照、规则隔离与历史记录。
- [rewritehttp_test.go](rewritehttp_test.go)：列表、增删改、错误处理及全局设置。
- 从仓库根目录运行 `go test ./internal/filtering` 验证该包；其他构建与验证入口见 [LOCAL_BUILD.md](../../LOCAL_BUILD.md)。这里列出的是验证入口，不代表本次已运行。
