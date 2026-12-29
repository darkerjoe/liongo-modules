# liongo-modules

Liongo 官方能力包仓库，包含两个独立项目：

```text
browser/           浏览器运行时、Workflow SPI、Runner 与参考实现
identity/          身份、密码哈希、OAuth 最小认证
```

完整文档位于团队文档中心，按项目独立维护：

```text
browser 文档：  C:\doc-workspace\liongo-modules\browser\README.md
identity 文档： C:\doc-workspace\liongo-modules\identity\README.md
仓库级文档：    C:\doc-workspace\liongo-modules\README.md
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
browser：  C:\doc-workspace\liongo-modules\browser\ARCHITECTURE.md
           C:\doc-workspace\liongo-modules\browser\api\README.md（见项目 README）
           C:\doc-workspace\liongo-modules\browser\docs\
identity： C:\doc-workspace\liongo-modules\identity\README.md
仓库级：   C:\doc-workspace\liongo-modules\ARCHITECTURE.md
           C:\doc-workspace\liongo-modules\docs\release-and-ci.md
```

## 版本

版本变更见 `CHANGELOG.md`；历史通过 Git 和 ADR 追踪。
当前框架基线为 `github.com/darkerjoe/liongo v0.40.3`；identity v0.1.3 依赖该基线，browser v0.3.0 不直接依赖框架。

## 约束

```text
模块只依赖框架公开子包 core，必要时 mcp
不依赖框架根门面，不 import internal
identity 与 browser 互不依赖
显式构造，不做 init 自动注册
凭据、真实 Profile、二维码与验证码不进入仓库
每个项目使用独立文档目录；不得把不同项目的文档混在一起
```
