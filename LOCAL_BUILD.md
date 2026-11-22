# 正式版定制构建

基于官方 v0.107.80 标签，提交 003d6e1e15e04127f6d6d5e2f5c1aa843130752a。

- 使用经典 client 界面，Makefile 默认 CLIENT_DIR 已设为 client。
- 经典界面固定简体中文，移除其他语言资源与切换入口。保留原有翻译调用用于维护文案；不加载浏览器语言检测。
- DNS 重写支持默认、中国移动、中国联通、中国电信、海外；按请求来源 IP 分类。海外识别依赖同批更新的中国地址集合，旧缓存未包含该集合时继续使用原有三网分类与默认回退。
- 数据源 china-operator-ip，无快照时启动下载，默认每 24 小时更新，可设为 1–720 小时；失败保留上次有效库。
- 中间 DNS 转发或代理可能遮蔽真实客户端网络。第三方控制器必须保留 operator 字段。
- 本地构建与服务器部署分别验证；本文件不记录当前部署状态，预览配置和示例 IP 仅用于本地验证。

构建顺序：先构建 client，再在仓库根目录编译 Go。前端写入 `build/static`，根 `main.go` 将 `build` 嵌入程序，不能复用不明来源的旧前端产物。

早期定制构建使用 `v0.107.80+operator.1`，证书托管说明从 `operator.2` 开始；这些是历史迭代标记，不是新构建必须使用的版本。发布时明确指定实际定制版本，目标程序的 `--version` 输出才是部署版本依据。

已有 client_v2 目录是上游未选用的前端源码，不参与本定制版编译。

证书托管（Linux）：

1. 在「设置 → 加密设置 → 自动申请与续签证书」填写单个域名或公网 IP、联系邮箱，再点「申请并启用自动续签」。
2. 使用内嵌的上游 acmesh-official/acme.sh 3.1.5（许可证位于 internal/home/acmebundle/LICENSE.md），固定 Let’s Encrypt，可选 HTTP-01 或 Cloudflare DNS-01 验证。系统需有 sh、openssl、curl 或 wget 及常用 POSIX 命令。HTTP 模式下，域名 A/AAAA 记录应指向本机；公网 TCP 80 可达，且端口空闲（进程有监听权限）或由 AdGuard HTTP 后台监听。无需 Nginx、宝塔或系统 cron。Cloudflare 模式使用同版本 dns_cf 插件和目标区域 Token，支持单个域名。
3. 签发成功后点击「填入下方 TLS 设置」，按需启用加密、配置端口并保存一次。之后 AdGuard 每小时检查，证书到续期窗口时调用 acme.sh；IP 使用 shortlived 配置。校验域名/IP、有效期及私钥后才切换证书对并调用 TLS 重载。
4. 设置、账户和私钥保存在工作目录 data/managed-acme，请限制访问，备份时妥善保护。最近一次 acme.sh 输出在 last-run.log。关闭托管不会删除或撤销现有证书。已有外部签发、DNS-01 或 Nginx 占用 80 的机器可保持原流程；本功能不接管已有 cron、代理、证书或防火墙。

## 本地开发构建

工具链以 [go.mod](go.mod)、[Makefile](Makefile) 和 [client/package.json](client/package.json) 为准；当前 Go 要求为 `1.27.3`。复用已有 Node/npm、Go 和依赖，只有首次准备或锁文件变化时才需要重新安装依赖。

PowerShell 在仓库根目录按顺序执行，前一步成功后继续：

```powershell
# 首次准备依赖时执行
npm --prefix client ci
npm --prefix client run build-prod
go build -o .\AdGuardHome.exe .
```

这是本机开发构建，不注入发布版本等 linker 元数据，也不安装或启动服务。`main_next.go` 只有 `next` build tag 时启用；当前定制版保持默认入口。

若已有 POSIX shell 与 make 环境，可使用项目现有 `make build` 流程，并通过 `VERSION`、`CHANNEL` 指定版本与渠道；[go-build.sh](scripts/make/go-build.sh) 负责版本、提交时间、CGO 和输出选项。PowerShell 不直接解释这些 shell 脚本，发布选项见 [scripts/README.md](scripts/README.md)。

## 按改动选择验证

从仓库根目录执行：

```powershell
npm --prefix client run typecheck
npm --prefix client run lint
npm --prefix client test
go test ./internal/filtering
go test ./internal/home -run 'Test(ACME|HTTPSCertificateRotation)'
```

这些是真实配置或测试文件对应的入口，不表示本次文档接入已经运行通过。浏览器测试使用 `npm --prefix client run test:e2e`，需要对应的浏览器和测试服务环境；涉及页面时结合实际页面验收。Linux 证书托管还需要目标系统验证，Windows 构建成功不能证明其运行成功。

项目已有 `make md-lint`，但 [md-lint.sh](scripts/make/md-lint.sh) 的固定文件清单未覆盖本次新增说明及根 README；检查这些文件时应显式指定文件。纯文档改动无需启动服务或执行完整业务测试。

## 开发导航

- [工作约定](docs/workflow.md)：文档、规格、任务与 Git 入口。
- [UI 规范](DESIGN.md)与[现用前端说明](client/README.md)。
- [运营商重写](internal/filtering/README.md)与[证书托管](internal/home/managed-acme.md)：实现边界、持久化、接口和验证缺口。
