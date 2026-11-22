# 项目开发入口

- 接手项目或调整开发流程时读 [docs/workflow.md](docs/workflow.md)；构建和验证读 [LOCAL_BUILD.md](LOCAL_BUILD.md)。
- 默认构建使用 `client`，默认后端入口为 `main.go`。修改经典界面时在 `client` 落地；切换 `client_v2` 或 `next` 后端属于独立范围。
- UI 改动前读根 [DESIGN.md](DESIGN.md)，复用现有公共组件和主题变量。
- 改运营商重写前读 [internal/filtering/README.md](internal/filtering/README.md)；改证书托管前读 [internal/home/managed-acme.md](internal/home/managed-acme.md)；改前端调用前读 [client/README.md](client/README.md)。契约改变时同步对应说明和已有 API Schema。
- 定制代码远端是 `private`；`origin` 是上游。保留嵌入前端的构建顺序，避免把旧 `build/static` 打进新 Go 程序。
