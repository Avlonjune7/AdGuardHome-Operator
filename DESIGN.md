# 管理界面规范

## 适用范围

当前定制版沿用经典 `client` 管理界面。本文件整理已有组件、主题和语言约定，不引入新的设计系统，也不批准视觉迁移。`client_v2` 是未启用的上游界面；如需启用，应另行确认设计和构建范围。

## 组件与布局

- 沿用 [App](client/src/components/App/index.tsx) 的 Header、主容器、Footer 和消息反馈结构。
- 页面标题与内容容器复用 [PageTitle](client/src/components/ui/PageTitle.tsx)、[Card](client/src/components/ui/Card.tsx)，表格、表单和弹窗沿用所在模块已经使用的公共能力。
- [Tabler.css](client/src/components/ui/Tabler.css) 是现有上游框架样式文件，包含 Bootstrap v4 版权说明；与项目自身 CSS 共同构成当前样式体系。沿用现有布局类，不在局部改动中引入另一套组件库。
- 响应式布局沿用 [Header.css](client/src/components/Header/Header.css) 等现有组件规则；新内容在原布局中适配，避免照搬个别页面的特殊宽度作为全局规范。

## 主题与排版

颜色与状态外观优先复用 [App/index.css](client/src/components/App/index.css) 中的 `:root` 与 `[data-theme='dark']` 变量，例如背景、文字、边框、卡片、控件、禁用状态和弹窗遮罩。现有样式并非全部 Token 化；局部维护应复用适用变量，不借机整体重写。

主题支持浅色、深色和跟随系统；新增组件应在现有主题机制下工作。正文沿用现有系统字体栈，字号、间距和表单样式优先使用公共组件及现有样式类，不另行复制一套数值。

## 文案与交互

[i18n.ts](client/src/i18n.ts) 固定简体中文。新增文案使用现有翻译资源和调用；来源线路名称统一为默认、中国移动、中国联通、中国电信、海外。

操作反馈沿用页面已有的加载、错误、禁用和消息提示。证书托管中的“申请”“填入路径”“保存 TLS 设置”保持独立含义，不能把申请成功显示成 TLS 已启用。规则编辑必须保留线路身份及已有启用状态。

## 验收与变更

UI 改动核对受影响页面的浅色/深色、桌面/窄屏，以及对应加载、错误和禁用状态；具体测试入口见 [LOCAL_BUILD.md](LOCAL_BUILD.md)。已有截图或其他前端的测试不替代本次页面验证。

需要改变此规范或迁移组件体系时，先说明原因和影响范围并取得明确授权；常规功能沿用当前体系。
