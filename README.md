# Liongo Modules

Liongo 官方能力包仓库。每个模块目录是独立 Go module、独立版本。

```text
identity   身份与认证
browser    通用浏览器运行时与 Workflow SPI
```

## 当前状态

T-003：identity 最小原型完成。

```text
identity   密码/OAuth 最小认证、HashPassword/VerifyPassword、内存 Store 与 PrincipalResolver 测试
browser    运行时公开 API 骨架（Manager/Worker/Context/Page）；行为由 T-004 实现
browser/workflow   Workflow SPI 类型与 Registry 已实现并有基本测试；
                  Runner 与参考 Workflow 由 T-005 提供
```

identity 密码哈希使用标准库 PBKDF2-HMAC-SHA256（600,000 次迭代、16 字节随机盐、32 字节密钥），编码格式与迁移策略见生态文档 ADR-0009。

## 设计与约束

规范位于生态文档仓库 `C:\eco-workspace\liongo-ecosystem`：

```text
design/module-sdk.md     模块布局、依赖边界与公开 API 约定
design/identity-api.md   identity v0 接口
design/browser-api.md    browser v0 接口
design/workflow-spi.md   Workflow SPI v0
```

框架文档位于 `C:\doc-workspace\liongo`；本轮与框架 v8.0.6 的对齐记录见 `design/framework-alignment.md`。

核心约束：

```text
模块只直接依赖框架公开子包 core/mcp，不依赖根门面与 internal
显式装配，不做 init 自动注册
Workflow SPI 只依赖标准库
不做运行时 plugin、自动下载或 Workflow 市场
不记录密码、token、cookie、二维码内容
```

## 本地开发

框架基线是 `v8.0.6`，模块坐标为 `github.com/darkerjoe/liongo/v8`；identity 通过该坐标 require 框架，并已提交 `go.sum`。本地联调仍可用 `go.work`，模块发布按各自版本策略执行（见生态文档 ADR-0008）。

本地 `go.work` 放在 `C:\eco-workspace\go.work`，不提交：

```text
go 1.26.0

use (
	./liongo-modules/identity
	./liongo-modules/browser
	C:/lg-workspace/liongo
)
```

在 `identity` 或 `browser` 目录下运行：

```text
go build ./...
go test ./...
```

## 目录

```text
identity/
  go.mod
  go.sum
  identity.go
  password.go
  identity_test.go
  password_test.go
browser/
  go.mod
  browser.go
  workflow/
    workflow.go
    workflow_test.go
```
