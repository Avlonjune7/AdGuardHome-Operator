# 原生 DoH 端口分离与业务迁移

本地开发和隔离验收已完成。生产升级、代理切换和公网续签验证留待单独安排。

## 范围

- 经典后台增加可选的 HTTPS 仅用于 DoH 模式。保持原有默认行为，拒绝强制 HTTPS 跳转冲突。检查安装完成后的 HTTP-01 监听选择，处理证书下载短暂 404 和重载失败。
- 实现单文件业务配置导出、预览及整体替换。只支持 v1 业务包，保留目标机的身份、监听和证书。操作限制见[使用说明](../../README.md)，接口见 [OpenAPI](../../openapi/openapi.yaml)。

## 验收依据

- 工作区执行 `python -B scripts/verify.py`，另对 `./internal/home ./internal/dnsforward ./internal/filtering` 执行 `go vet` 和 `go test -count=1`。Chrome 实测导出、损坏包提示、预览、确认和分离开关保存，检查桌面及 375 px 宽度。
- 在 Debian WSL 运行[双节点测试](../../internal/home/migration_internal_test.go)。使用两个临时目录、不同账号和测试证书，端口由系统分配。无外部代理。覆盖普通 DNS、HTTPS、HTTP/3、客户端 ID、四条运营商线路和强制默认、未认证、重复应用、过期预览、失败回退及中断后的启动恢复。
- 安装端口选择和下载重试通过替身模拟。证书轮换使用本地测试证书。未访问公网 CA，未验证生产首轮自动续签。未修改生产监听器、Nginx 或定时器。

## 复测双节点

按[本地构建说明](../../LOCAL_BUILD.md)生成经典前端，再在 Linux 仓库根目录执行以下命令。测试使用回环地址及独立进程，勿传入正在使用的服务配置。

```sh
testdir=$(mktemp -d)
go build -o "$testdir/AdGuardHome" .
AGH_TEST_BINARY="$testdir/AdGuardHome" go test -count=1 ./internal/home -run '^Test(DoHBusiness|ACME|HTTPSCertificateRotation)'
```
