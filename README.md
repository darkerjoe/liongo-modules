# liongo-modules

Liongo 官方能力包仓库，包含 `identity`、`browser` 及 `browser/workflow` SPI。

完整文档位于团队文档中心：

```text
C:\doc-workspace\liongo-modules
```

## 模块

```text
identity/          身份、密码哈希、OAuth 最小认证
browser/           浏览器运行时、会话/Page 能力和 Workflow Runner
browser/workflow/  Workflow SPI
browser/reference/ 参考 Workflow
```

## 文档入口

```text
C:\doc-workspace\liongo-modules\README.md
C:\doc-workspace\liongo-modules\ARCHITECTURE.md
C:\doc-workspace\liongo-modules\api\README.md
C:\doc-workspace\liongo-modules\docs\test-guide.md
C:\doc-workspace\liongo-modules\docs\deployment.md
C:\doc-workspace\liongo-modules\docs\operations.md
```

## 版本

版本变更见 `CHANGELOG.md`；历史通过 Git 和 ADR 追踪。
当前框架主线为 `github.com/darkerjoe/liongo v0.40.2`；identity v0.1.2 已依赖该基线，browser v0.3.0 不直接依赖框架。

## 约束

```text
模块只依赖框架公开子包 core，必要时 mcp
不依赖框架根门面，不 import internal
显式构造，不做 init 自动注册
凭据、真实 Profile、二维码与验证码不进入仓库
```
