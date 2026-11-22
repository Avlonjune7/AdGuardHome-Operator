# 项目工作约定

## 文档职责

本仓库维护 AdGuard Home 运营商定制版。当前开发入口是经典 `client` 和默认 Go 后端；`client_v2`、`internal/next` 保留上游源码，不属于本次定制版接入文档的完整调查范围。

| 信息 | 权威位置 | 读取与更新时机 |
| --- | --- | --- |
| 安装、配置与升级 | [根 README](../README.md) | 用户使用方式变化时 |
| 本地构建与验证入口 | [LOCAL_BUILD.md](../LOCAL_BUILD.md) | 接手项目、构建方式变化时 |
| UI 约束 | [DESIGN.md](../DESIGN.md) | 修改界面前；规范变更须有明确授权 |
| 运营商重写实现 | [模块说明](../internal/filtering/README.md) | 修改重写匹配、数据更新或 API 时 |
| 证书托管实现 | [模块说明](../internal/home/managed-acme.md) | 修改证书申请、续签或 TLS 接入时 |
| 现用前端入口 | [client/README.md](../client/README.md) | 修改定制界面、状态或 API 调用时 |
| HTTP API 契约 | [OpenAPI](../openapi/openapi.yaml) 与 [维护说明](../openapi/README.md) | 修改已有 API 字段或兼容性时；未收录的定制接口见对应模块说明 |
| 上游技术背景 | [AGHTechDoc.md](../AGHTechDoc.md)、[HACKING.md](../HACKING.md) | 涉及上游模块时按需查阅，并核对当前实现 |

功能规格约定存放于 `docs/specs/`，复杂任务记录约定存放于 `docs/tasks/`；这两个目录尚未建立，有实际内容时再创建。模块说明描述当前实现，不替代经用户确认的功能规格。

## 任务记录

本次接入采用本地 Markdown 记录复杂任务；GitHub remote 的存在不代表采用 GitHub Issues 作为 tracker。每次复杂任务使用 `docs/tasks/YYYY-MM-DD-主题.md`，记录范围、验收、状态和必要结果，状态采用“计划中、进行中、受阻、已完成”。小改动无需单独创建任务文件。

任务完成后保留结果与验证依据。区分配置中存在的命令、实际执行通过的验证、未执行或受阻的验证；同步本次受影响文档，无需重新运行整套初始化。

## Git 与本地内容

- `private` 指向 [定制仓库](https://github.com/Avlonjune7/AdGuardHome-Operator)，`origin` 指向 [上游仓库](https://github.com/AdguardTeam/AdGuardHome)。操作远端前核对目标，不因远端名为 `origin` 就向其发布定制改动。
- 沿用现有分支和历史。提交、推送、发布和部署按各次任务授权执行。
- `_archive/` 是本机清理时保留的旧仓库与产物，通过 `.git/info/exclude` 忽略，不是当前源码或运行依赖。
- 依赖、构建产物及运行配置沿用根 `.gitignore`。运行数据、证书、私钥和 Token 不写入文档或提交。

发现规格与实现不一致时记录双方依据，先解决差异；不能仅凭当前代码改写已批准要求。
