# Liongo Modules

Liongo 官方能力包仓库。每个模块目录是独立 Go module、独立版本。

```text
identity   身份与认证
browser    通用浏览器运行时与 Workflow SPI
```

## 当前状态

```text
identity   密码/OAuth 最小认证、HashPassword/VerifyPassword、内存 Store 与 PrincipalResolver 测试
           v0.1.1：未知用户/无密码哈希账号执行等成本虚拟 PBKDF2，缓解时间侧信道
browser    基于 Rod v0.116.2 的 Manager/Worker/Context/Page 运行时与冒烟测试
           v0.1.1：x/text 依赖升级；参考 Workflow 仅允许 http/https
           v0.1.2：Runner Profile 早校验；Upload 拒绝目录
           v0.2.0：Rod 驱动；持久 Profile 跨 Run 复用；AutoDownloadBrowser；Runner.Close
           v0.3.0：Manager 会话池/空闲回收/健康检查、Page 池、扩展 Page 能力、检查点、AccountManager、Page beforeunload 修复
browser/workflow   Workflow SPI 类型与 Registry；Runner 与 Schema 校验
browser/reference  参考 Workflow（reference.page-info）
```

identity 密码哈希使用标准库 PBKDF2-HMAC-SHA256（600,000 次迭代、16 字节随机盐、32 字节密钥），编码格式与迁移策略见生态文档 ADR-0009。

browser 运行时每个 Context 拥有独立 Chrome 进程与 user data dir；`Profile` 非空时使用持久目录，空时为临时目录。`Headless=false` 为可见窗口，`true` 为 headless；`NoSandbox` 默认关闭；支持 `ExecutablePath`、`LIONGO_BROWSER_PATH`、系统浏览器查找和显式 `AutoDownloadBrowser`。详见生态文档 ADR-0011、ADR-0015 与 `design/browser-api.md`。

browser v0.3.0 的 Manager 持有持久 Profile 浏览器会话池、Page 池、空闲回收与健康检查；Runner 每 Run 租用 Context。Workflow SPI 扩展了键盘、Frame/Shadow、DropFiles、Cookie/Storage、下载、网络观察/拦截、检查点；AccountManager 提供账号级串行化。参考 Workflow 位于 `browser/reference`（`reference.page-info`）。详见 ADR-0012、ADR-0015、ADR-0016 与 `design/`。

## 设计与约束

规范位于生态文档仓库 `C:\eco-workspace\liongo-ecosystem`：

```text
design/module-sdk.md     模块布局、依赖边界与公开 API 约定
design/identity-api.md   identity v0 接口
design/browser-api.md    browser v0 接口
design/workflow-spi.md   Workflow SPI v0
```

框架文档位于 `C:\doc-workspace\liongo`；本轮与框架 v8.0.6 的对齐记录见 `design/framework-alignment.md`。用户文档位于 `C:\eco-workspace\liongo-ecosystem\docs`。

核心约束：

```text
模块只直接依赖框架公开子包 core/mcp，不依赖根门面与 internal
显式装配，不做 init 自动注册
Workflow SPI 只依赖标准库
不做运行时 plugin、Workflow 自动下载或 Workflow 市场；浏览器下载必须显式开启 AutoDownloadBrowser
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
	../lg-workspace/liongo
)
```

在 `identity` 或 `browser` 目录下运行：

```text
go build ./...
go test ./...
```

browser 的冒烟测试需要 Chrome/Chromium/Edge；找不到浏览器时测试会跳过，可用 `LIONGO_BROWSER_PATH` 指定可执行文件。该变量也是运行时优先于系统自动查找的路径。

## CI 与发布

CI 工作流位于 `.github/workflows/ci.yml`：

```text
browser job   自包含；运行 gofmt / go build / go vet / go test
identity job  需要读取框架私有仓库；依赖仓库 secret LIONGO_REPO_TOKEN
              （对 darkerjoe/liongo 有读权限）；未配置时发出警告并跳过身份模块构建/测试
```

模块使用独立 tag，格式为 `<module>/vX.Y.Z`：

```text
identity/v0.1.0
identity/v0.1.1  认证时间侧信道缓解（未知用户执行等成本虚拟校验）
browser/v0.1.0
browser/v0.1.1  安全补丁：x/text 依赖升级、参考 Workflow 仅允许 http/https
browser/v0.1.2  代码复审修复：Runner Profile 早校验、Upload 拒绝目录
browser/v0.2.0  Rod 驱动、持久 Profile 会话复用、AutoDownloadBrowser、Runner.Close
browser/v0.3.0  会话池/空闲回收/健康检查、Page 池、扩展 Page 能力、检查点、AccountManager、Page beforeunload 修复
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
  go.sum
  browser.go
  manager.go
  worker.go
  context.go
  page.go
  runner.go
  browser_test.go
  runner_test.go
  workflow/
    workflow.go
    workflow_test.go
  reference/
    workflow.go
```
