# 经典管理界面

这是当前定制版默认构建的 React 前端，使用 Redux 与现有公共组件。[webpack.common.js](webpack.common.js) 定义 `main`、`install`、`login` 三个入口并输出到 `../build/static`，随后由根 Go 程序嵌入。另一套 `client_v2` 不参与默认构建。

本说明覆盖构建入口、UI 基础和两项定制功能，不是所有上游页面的逐模块说明。构建与检查见 [LOCAL_BUILD.md](../LOCAL_BUILD.md)，视觉与组件复用见根 [DESIGN.md](../DESIGN.md)。

## 公共入口

- [src/index.tsx](src/index.tsx) 创建 Redux Provider，加载 App、样式和语言资源。
- [App](src/components/App/index.tsx) 组织路由和 Header、Footer、消息反馈等公共区域。
- [i18n.ts](src/i18n.ts) 只加载简体中文资源，默认和回退语言均为 `zh-cn`；文案继续使用现有翻译调用。
- [Api.ts](src/api/Api.ts) 与 [fetch.ts](src/api/fetch.ts) 负责同源 `control` API 调用。接口路径与序列化行为应在调用链中核对，不另建重复客户端。

## 运营商重写

[Rewrites](src/components/Filters/Rewrites/index.tsx) 组合规则表格、新增/编辑弹窗和运营商库状态。表单保留 `operator` 与 `enabled`，更新请求使用 `{ target, update }`；删除也携带运营商身份。中文线路名称来自 [rewriteOperators.ts](src/helpers/rewriteOperators.ts)。

来源选项包含默认、移动、联通、电信与海外（`overseas`）。规则列表和查询日志复用同一个标签函数；海外分类继续使用现有 IP 库更新面板。海外的地址库定义及旧缓存回退以[后端模块说明](../internal/filtering/README.md)为准。

[actions/rewrites.ts](src/actions/rewrites.ts) 与 [reducers/rewrites.ts](src/reducers/rewrites.ts) 管理列表、设置和请求状态。增删改成功后刷新列表，全局启停后刷新设置。页面每 30 秒刷新设置；[OperatorUpdates](src/components/Filters/Rewrites/OperatorUpdates.tsx) 在更新运行期间另以 2 秒周期查询状态。

周期提交到 `POST /control/rewrite/operator/interval`，允许 1–720 小时；立即更新调用 `POST /control/rewrite/operator/refresh`。规则匹配、持久化与 OpenAPI 缺口见[后端模块说明](../internal/filtering/README.md)。

专项测试 [rewriteOperators.test.tsx](src/__tests__/rewriteOperators.test.tsx) 检查表单线路、编辑保留禁用状态、中文标签和删除身份；不代表已经覆盖周期调整、轮询和全部 Redux 交互。

## 证书托管与 TLS 表单

[ManagedCertificate](src/components/Settings/Encryption/ManagedCertificate.tsx) 直接读取 `acme/status` 并提交 `acme/config`，任务运行中每 3 秒刷新。Token 使用组件本地状态，提交成功后清空，服务端只回 `hasCFToken`。

“填入下方 TLS 设置”通过 [Form](src/components/Settings/Encryption/Form.tsx) 修改证书路径与私钥路径并触发校验，不保存 TLS 配置。用户随后启用并保存，由 [Encryption](src/components/Settings/Encryption/index.tsx)、[actions/encryption.ts](src/actions/encryption.ts) 调用 `tls/validate`、`tls/configure`。后端生命周期与 HTTPS 使用要求见[证书托管说明](../internal/home/managed-acme.md)。

当前 `client` 没有该托管组件的专项测试，不能借用 `client_v2` 的测试结果证明经典页面已验证。页面验收应分别检查申请状态、填入路径、保存 TLS 及实际新连接证书。
