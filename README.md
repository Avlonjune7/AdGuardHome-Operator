# AdGuard Home 运营商定制版

基于 AdGuard Home v0.107.80，提供简体中文管理界面，并按客户端来源为同一域名返回不同 DNS 地址。

```text
app.example.com A  ← 中国移动客户端  → 203.0.113.10
app.example.com A  ← 其他或未知来源  → 203.0.113.20（默认记录）
```

## Quick Start

全新安装需要 Linux（amd64 或 arm64）、systemd、curl 和 root 或 sudo 权限。

```sh
curl -fsSL https://github.com/Avlonjune7/AdGuardHome-Operator/releases/latest/download/install.sh -o install.sh &&
  sh install.sh
```

- 安装脚本校验对应架构安装包的 SHA-256，并安装和启动 `AdGuardHome` 服务。
- 在浏览器打开服务器的 TCP 3000 端口完成向导，设置管理账号、管理端口和 DNS 监听端口。初次配置时限制管理端口的访问来源。
- 已存在服务或安装目录时脚本会退出。已有实例使用下方升级步骤，安装包和校验文件见 [GitHub Releases](https://github.com/Avlonjune7/AdGuardHome-Operator/releases/latest)。

## 核心用法

### 按来源重写 DNS

1. 打开「过滤器 → DNS 重写」，先为业务域名添加默认地址，再按需添加中国移动、中国联通、中国电信和海外地址。
2. 在「运营商 IP 库」输入单个 IPv4 或 IPv6，查看自动归属和实际选线。需要覆盖时，指定线路或选择「强制默认」。
3. 从对应网络查询业务域名，核对返回地址和「查询日志 → 客户端」识别到的来源。

装有支持 HTTPS 的 `kdig` 时，替换下方示例域名和端口后，通过 DoH 查询。

```sh
kdig @dns.example.com -p 8443 +https=/dns-query +tls-ca app.example.com A
```

| 线路 | 选择规则 |
| --- | --- |
| 三家运营商 | 按 AdGuard Home 看到的客户端来源 IP 匹配 |
| 海外 | 未命中三家运营商、且不在中国地址集合内的公网 IP |
| 默认 | 来源未知、没有适用规则或手动选择「强制默认」时使用 |

<details>
<summary>来源识别与 IP 库</summary>

- A、AAAA 记录分别匹配对应类型的线路。递归 DNS 或反向代理可能影响看到的来源 IP，以查询日志显示为准。
- 手动规则保存在工作目录的 `data/operator-overrides.json`，重启或更新 IP 库后保留。删除规则后恢复自动选线。
- 日志标签显示自动识别的来源分类，手动设置后的实际线路在「运营商 IP 库」中查看。
- [运营商 IP 库](https://github.com/gaoyifan/china-operator-ip) 默认每 24 小时刷新。更新失败时继续使用上次成功加载的数据。
- 海外分类依赖中国地址集合，旧缓存未加载该集合时保留三网识别，其余来源走默认。

</details>

### 加密 DNS

| 场景 | 配置 |
| --- | --- |
| 面板申请证书 | 在「设置 → 加密设置 → 自动申请与续签证书」填写域名或公网 IP 和邮箱，签发后点「填入下方 TLS 设置」，启用加密并保存 |
| HTTP 验证 | 单个域名或公网 IP。签发和续期期间，公网 TCP 80 须可达本机，并由面板监听或留空供验证占用 |
| Cloudflare DNS 验证 | 单个托管域名。通过 HTTPS 管理面板填写目标区域具备 Zone Read 和 DNS Edit 权限的 Token。保护服务托管目录及备份 |
| 外部续签 | 保留外部续签任务，在「加密设置」填写它实际更新的完整证书链和私钥路径 |

- 面板托管需要 `sh`、`openssl` 和 `curl` 或 `wget`，服务持续运行时每小时检查续签状态。
- 选择 HTTPS 8443 时允许客户端访问该端口。DoH 使用 `https://dns.example.com:8443/dns-query`，也可用短路径 `/ai`。
- 使用反向代理时，两条路径转发到同一实例并沿用可信代理设置。证书必须覆盖客户端实际连接的域名或公网 IP。

### 源码与升级

- [本地构建与验证](LOCAL_BUILD.md) 给出前端构建和 Go 编译顺序。经典前端 `client` 的构建产物会嵌入 [main.go](main.go) 生成的程序。
- 通过 [定制版发布页](https://github.com/Avlonjune7/AdGuardHome-Operator/releases/latest) 选对应架构的包并核对 SHA-256。面板里的上游更新可能覆盖定制功能。
- 以目标程序的 `--version` 核对实际部署版本。确认新包包含所需功能后再切换。

<details>
<summary>已有 systemd 实例的升级与回退</summary>

以下示例假设服务名为 `AdGuardHome`，程序、配置和工作目录均在 `/opt/AdGuardHome`。从解包后包含新程序的目录运行。

```bash
systemctl show AdGuardHome -p ExecStart -p WorkingDirectory
```

核对路径后预留维护窗口。停服备份耗时取决于数据量。

```bash
bash -e <<'UPGRADE'
app=/opt/AdGuardHome
backup="/opt/adguard-backups/$(date +%Y%m%d-%H%M%S)"
sudo install -d -m 0700 "$backup"
sudo install -m 0755 ./AdGuardHome "$app/AdGuardHome.new"
sudo "$app/AdGuardHome.new" --check-config -c "$app/AdGuardHome.yaml" -w "$app"
sudo systemctl stop AdGuardHome
if ! sudo cp -a "$app/AdGuardHome" "$app/AdGuardHome.yaml" "$app/data" "$backup/"; then
  sudo systemctl start AdGuardHome
  exit 1
fi
printf '本次备份目录 %s\n' "$backup"
sudo mv "$app/AdGuardHome.new" "$app/AdGuardHome"
sudo systemctl start AdGuardHome
systemctl is-active AdGuardHome
"$app/AdGuardHome" --version
UPGRADE
```

等待 DNS 就绪，从实际客户端核对解析结果。如持续失败，停服后从记录的备份目录恢复旧程序和 `AdGuardHome.yaml`，再启动服务验证。此回退保留现有查询数据，外部证书及续签任务由原管理工具备份。

</details>

## License

[GPL-3.0](LICENSE.txt) · [上游 AdGuard Home](https://github.com/AdguardTeam/AdGuardHome)
