# Changelog

## Unreleased

- 文档按项目拆分：browser → `C:\doc-workspace\liongo-modules\browser`，identity → `C:\doc-workspace\liongo-modules\identity`，平台 Workflow 文档归入 `C:\doc-workspace\liongo-workflows`
- browser / identity 模块目录补充 README 与 LICENSE
- CI 增加模块依赖方向检查与 Go 文件头检查
- 清理 browser 包注释中的旧设计文档引用
- 文档迁入团队文档中心 `C:\doc-workspace\liongo-modules`（历史）
- `identity` 框架依赖对齐调整（未发布）

## identity/v0.1.3 - 2026-12-29

### Changed

- 框架依赖基线升级到 `github.com/darkerjoe/liongo v0.40.3`，纳入 x/net GO-2026-7052 与 WriteAny 修复。

## identity/v0.1.2 - 2026-12-27

### Changed

- 框架依赖基线升级到 `github.com/darkerjoe/liongo v0.40.2`。

## identity/v0.1.1 - 2026-12-21

### Security

- 未知用户或无密码哈希账号执行等成本虚拟 PBKDF2，缓解认证时间侧信道。

## identity/v0.1.0 - 2026-12-20

### Added

- 密码哈希/校验、最小 OAuth 认证、内存 Store 与 PrincipalResolver。

## browser/v0.3.0 - 2026-12-21

### Added

- 会话池、Page 池、空闲回收、健康检查、扩展 Page 能力、检查点、AccountManager。
- 修复 Page beforeunload 释放阻塞。

## browser/v0.2.0 - 2026-12-21

### Added

- Rod 驱动、持久 Profile 会话复用、Runner.Close、AutoDownloadBrowser。

## browser/v0.1.2 - 2026-12-21

### Fixed

- Runner Profile 早校验；Upload 拒绝目录。

## browser/v0.1.1 - 2026-12-21

### Security

- 升级 x/text 依赖；参考 Workflow 仅允许 http/https。

## browser/v0.1.0 - 2026-12-20

### Added

- 浏览器运行时、Workflow SPI、Runner 和参考 Workflow。
