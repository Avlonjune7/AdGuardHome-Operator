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

### 分开管理端口和 DoH

1. 先确认自己能通过 HTTP 端口登录，例如 `http://服务器IP:8080/`。公网开放这个端口会公开登录页，密码、会话和迁移内容均以明文传输。建议通过防火墙限制管理来源。
2. 在「设置 → 加密设置」启用加密，填好证书和 HTTPS 端口（例如 8443），关闭「HTTPS 自动重定向」，打开「HTTPS 仅用于 DoH」并保存。该开关对应 `tls.https_doh_only`，默认关闭。切换后请从 HTTP 管理端口登录。
3. 用客户端测试 `https://服务器IP:8443/ai` 或 `/dns-query`。HTTPS 的首页、登录页和管理 API 应返回 404。原有普通 DNS 端口、客户端 ID 路径和证书续签设置保持不变。关闭分离开关即可恢复共用入口。

此模式由 AD 直接监听，无需新增 Nginx。开关不会替你更改监听地址、端口映射或防火墙。已有代理的节点须先安排切换，避免端口冲突。HTTP 验证仍需公网 TCP 80。

### 业务配置迁移

两端均需升级到支持此功能的版本并启用管理员登录。旧 YAML、压缩包和其他格式无法导入。

1. 在源节点打开「设置 → 业务配置迁移」，导出 JSON 文件（最多 16 MiB）。只使用可信来源的文件，校验值仅用于发现损坏。导出前检查自定义规则、订阅名称及 URL 中是否含敏感信息。
2. 在目标节点选择文件，点击「预览差异」。检查将删除和替换的规则。每台机器仅保留最近一次预览，10 分钟内有效。业务配置变更、服务重启或预览失效后须重新预览。
3. 确认后整体覆盖下表中的业务范围。新增且启用的订阅需要在目标机下载。更改 DNS 选项会重新配置解析服务并检查 `example.org` 的 IPv4 解析，可能短暂中断。导入后刷新页面，核对选线结果和管理入口。

| 处理 | 内容 |
| --- | --- |
| 覆盖 | 上游、引导和备用 DNS、模式、缓存、DNSSEC、禁用 IPv6 选项，默认和运营商重写、单 IP 覆盖、过滤订阅和自定义规则、运营商库与更新周期 |
| 保留 | 管理账号、客户端设备、访问控制、监听地址、端口、分离开关、TLS、ACME、DHCP、本机路径、日志和统计。若源机没有运营商库快照，保留目标机的库 |
| 需另行处理 | 外部上游文件、本地过滤列表、含认证信息或参数的 URL、DNS Stamp 及非标准上游路径等会阻止迁移，请移除相关依赖后在目标机另行设置 |

确认前不会写配置。应用前服务在配置文件旁创建仅本机使用的 `.migration-pending` 回退文件，包含原配置和运营商数据，请按敏感文件保护。写入、下载或解析检查失败时自动回退。中途退出时下次正常启动先恢复，成功后移除回退文件。迁移文件不含本机账号和证书，整机恢复仍需另行备份。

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
