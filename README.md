# AdGuard Home 运营商定制版

基于 AdGuard Home 正式版 **v0.107.80**，使用简体中文管理界面。可以给同一域名分别设置中国移动、中国联通、中国电信、海外和默认解析地址，也可以在查询日志里查看客户端 IP 的来源分类。已有文档记录的定制版本标记为 `v0.107.80+operator.7`；实际部署版本以目标程序的 `--version` 输出为准，仓库新增功能须构建并部署后才能使用。

## 在新 Linux 服务器上安装

在使用 systemd 的新 Linux 服务器上执行：

```bash
curl -fsSL https://github.com/Avlonjune7/AdGuardHome-Operator/releases/latest/download/install.sh | sh
```

脚本自动选择 amd64 或 arm64 安装包，校验 SHA-256 并启动系统服务。以 root 或有 sudo 权限的账号执行。已有安装会退出，请使用下方的升级步骤。手动下载或升级时，可从 [GitHub Releases](https://github.com/Avlonjune7/AdGuardHome-Operator/releases/latest) 获取对应架构的安装包与校验文件。

浏览器访问 `http://服务器IP:3000`，按向导设置管理账号、管理端口和 DNS 监听端口。首次配置时仅向自己的管理 IP 开放 TCP 3000。如果准备让面板管理证书，可选 8080 作为管理端口，并为证书验证预留 TCP 80。

## 配置加密 DNS 和证书续签

按服务器上已有的证书管理方式选择一项。

| 服务器环境 | 配置方式 |
| --- | --- |
| 新机，由 AdGuard Home 管理证书 | 安装 `sh`、`openssl` 和 `curl` 或 `wget`。在「设置 → 加密设置 → 自动申请与续签证书」填写客户端将要访问的域名或公网 IP 和联系邮箱，点击「申请并启用自动续签」。签发成功后点击「填入下方 TLS 设置」，勾选「启用加密」，设置 HTTPS 端口并保存。 |
| 已有 Nginx、acme.sh 等外部续签任务 | 保留现有续签任务，面板托管保持关闭。在「加密设置」填写外部任务实际更新的完整证书链和私钥路径。AdGuard Home 从这些路径加载更新后的证书。 |

面板支持两种 Let's Encrypt 验证方式。

- **HTTP** 支持单个域名或公网 IP。申请和续签时公网 TCP 80 都要能到达本机，且该端口须空闲或由 AdGuard Home 的 HTTP 管理服务监听。使用域名时，指向该名称的 A/AAAA 记录应能到达本机。
- **Cloudflare DNS** 支持单个托管在 Cloudflare 的域名，无需开放 80 端口。通过 HTTPS 管理面板选择此项，填写对目标区域有 Zone Read 和 DNS Edit 权限的 API Token。申请与续签都会自动创建和清理验证用的 TXT 记录。Token 保存在服务器的托管工作目录中，请保护该目录及其备份。

面板会每小时检查续签状态，服务需要持续运行。

如果 HTTPS 端口选 **8443**，在服务器防火墙和云安全组放行 TCP 8443，客户端的 DoH 地址填 `https://证书域名或IP:8443/dns-query`。通过 IP 连接时，要申请包含该公网 IP 的证书。普通 DNS、DoT 和 DoQ 可按实际使用的协议开放相应端口。

## 配置运营商 DNS 重写

打开「过滤器 → DNS 重写」，给业务域名添加一条默认记录，再按需为同一域名添加中国移动、中国联通、中国电信和海外的目标 IP。只配置默认记录时，各来源都会收到默认地址。

“海外”表示未命中三家运营商、且不在数据源中国地址集合内的公网 IP，不是精确地理定位。国内其他网络、内网与特殊用途地址、无法可靠分类的来源继续走默认；没有适用的海外规则时也回退默认。IPv4 和 IPv6 均参与识别，A、AAAA 按各自规则回退。

海外分类复用现有「运营商 IP 库」更新面板，随三家运营商库一起下载中国地址集合。旧缓存尚未包含中国集合时仍可识别三家运营商，其余走默认；成功更新后启用海外识别，无需重新创建原规则。

运营商识别使用 AdGuard Home 看到的客户端来源 IP。若查询经过公共递归 DNS 或代理转发，请在「查询日志 → 客户端」核对实际来源。IP 命中运营商库时会显示中文名称，未识别时只显示地址。运营商数据默认每 24 小时更新，下载失败会继续使用上次成功加载的数据。[运营商 IP 库](https://github.com/gaoyifan/china-operator-ip)

**验证解析。** 从实际客户端网络通过自己的 DoH 地址查询重写域名，核对返回 IP 和查询日志中的客户端运营商。配置了多条线路时，分别从对应运营商网络测试。装有支持 HTTPS 的 `kdig` 时，可用下面的命令（将示例域名换成实际证书名称和业务域名）。

```bash
kdig @dns.example.com -p 8443 +https=/dns-query +tls-ca app.example.com A
```

## 升级已有实例与回退

使用本仓库构建的程序升级。面板中的上游官方更新会安装官方构建，可能覆盖定制功能。以下示例假设服务名为 `AdGuardHome`，安装与工作目录均为 `/opt/AdGuardHome`，配置和数据位于该目录中。先核对本机服务路径，再从**新程序所在目录**执行。升级会短暂停止解析。

```bash
# 以下操作在同一个 Bash 会话内执行
set -e
systemctl show AdGuardHome -p ExecStart -p WorkingDirectory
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
echo "本次备份目录 $backup"
sudo mv "$app/AdGuardHome.new" "$app/AdGuardHome"
sudo systemctl start AdGuardHome
systemctl is-active AdGuardHome
"$app/AdGuardHome" --version
```

升级后再查询一次业务域名。若需回退，在服务器上用本次备份目录替换下面的示例路径。以下命令恢复旧程序和配置，保留现有查询数据。外部证书和续签任务由原管理工具单独备份。

```bash
set -e
app=/opt/AdGuardHome
backup=/opt/adguard-backups/替换为本次备份目录名
sudo test -x "$backup/AdGuardHome"
sudo test -s "$backup/AdGuardHome.yaml"
sudo systemctl stop AdGuardHome
sudo cp -a "$backup/AdGuardHome" "$backup/AdGuardHome.yaml" "$app/"
sudo systemctl start AdGuardHome
systemctl is-active AdGuardHome
```

## 开发与维护

从[本地构建说明](LOCAL_BUILD.md)进入开发流程，文档和任务维护遵循[工作约定](docs/workflow.md)。当前构建使用[经典前端 client](client/README.md)，界面修改遵循根 [DESIGN.md](DESIGN.md)。

定制功能实现见[运营商 DNS 重写](internal/filtering/README.md)和[证书托管](internal/home/managed-acme.md)。上游技术资料保留在 [AGHTechDoc.md](AGHTechDoc.md)，接口契约见 [OpenAPI](openapi/README.md)。本次接入文档覆盖当前定制功能和构建入口，不表示对全部上游模块、`client_v2` 或实验后端完成了源码审查。

项目沿用上游 GPL-3.0 许可证。[许可证](LICENSE.txt) · [上游 AdGuard Home](https://github.com/AdguardTeam/AdGuardHome) · [上游使用文档](https://github.com/AdguardTeam/AdGuardHome/wiki)
