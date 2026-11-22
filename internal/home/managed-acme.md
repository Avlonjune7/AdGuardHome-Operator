# 证书托管

本说明覆盖 [managedacme.go](managedacme.go) 及其 HTTP、TLS 接入，不替代整个 `home` 包的架构说明。用户操作见[根 README](../../README.md)，界面实现见 [ManagedCertificate](../../client/src/components/Settings/Encryption/ManagedCertificate.tsx)。

## 入口与接口

[home.go](home.go) 调用 `startACME`，传入数据目录、HTTP 注册器和 `tlsManager.reload`。控制接口通过现有注册器与认证链；HTTP 验证路径由 [authhttp.go](authhttp.go) 的认证例外放行，`challenge` 只服务合法挑战文件。

- `GET /control/acme/status`：返回 `settings`、`hasCFToken`、`running`、`supported`、`message`、到期信息和证书路径，不回显 Cloudflare Token。
- `POST /control/acme/config`：使用 `Enabled`、`Target`、`Email`、`Method` 和可选 `CFToken`。实现仅支持 Linux；任务运行中拒绝修改。请求体上限为 2048 字节，启用时执行 `acmeConfig.validate`。
- HTTP 模式接受单个域名或符合校验的公网 IP；Cloudflare DNS 模式接受单个域名。保持目标不变且省略 Token 时可沿用已存 Token。停用保留原有设置和证书，不撤销证书。

这些定制接口尚未收录于根 OpenAPI；维护调用方时以这里链接的实现和前端为依据，并评估补齐契约。

## 执行与发布

保存启用配置会启动异步任务；后台每小时检查，已有任务运行时不再并发启动。单次任务超时为 12 分钟，证书剩余有效期超过总有效期一半时跳过签发。`run` 调用内嵌的第三方 [acmebundle](acmebundle/) 脚本，使用 Let's Encrypt；IP 证书带 shortlived 参数。

HTTP 模式使用 webroot。AdGuard HTTP 服务没有占用 80 端口时，任务自行临时监听 `:80`；公网连通性由部署环境保证。Cloudflare 模式使用内嵌 `dns_cf.sh`，通过 `CF_Token` 环境变量传入 Token，不要求监听 80。

`publish` 验证证书与私钥匹配、目标名称及有效期后，写入新的 `pair-*` 目录并原子切换 `current` 符号链接，随后调用 TLS reload。无效证书不会替换现有证书。第三方脚本内部行为不属于本说明的完整源码调查范围。

## 持久化与 TLS 边界

工作目录下的 `data/managed-acme` 保存设置、ACME 账户、Token、证书、私钥和 `last-run.log`。目录和文件创建权限参数分别为 `0700`、`0600`；整个目录都应作为敏感运行数据保护与备份。文档只记录配置名称和用途，不复制实际值。

签发成功后，前端“填入下方 TLS 设置”只修改表单；用户仍需启用加密并保存。只有 TLS 已启用且配置指向对应文件时，[tls.go](tls.go) 的 `tlsManager.reload` 才会读取更新。reload 的失败记录于日志，不通过发布回调返回，因此托管任务成功不等于线上 TLS 已经切换成功。验收需核对实际监听器的新连接证书。

管理 API 使用页面同源请求，前端没有强制 HTTPS 的检查。通过 HTTPS 管理面板提交 Cloudflare Token 是使用要求，不能把密码输入框当作传输加密保证。

## 验证入口

[managedacme_internal_test.go](managedacme_internal_test.go) 覆盖挑战路径、配置校验、证书发布、连接保持与证书轮换、重启后状态恢复及 Token 不回显。从仓库根目录运行 `go test ./internal/home -run 'Test(ACME|HTTPSCertificateRotation)'` 可选择这些用例；平台相关逻辑仍需在目标 Linux 环境验证。

本次文档接入未申请真实证书、调用 Cloudflare 或验证部署。当前经典前端没有证书托管组件的专项测试；后续变更需按实际风险补充验证。
