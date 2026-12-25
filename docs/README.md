# 文档

每类内容只写在一处；其他文档需要时链接过去，不复制。规则以 [AGENTS.md](../AGENTS.md) 和 [writing.md](writing.md) 为准；其他文档与代码不一致时以代码为准。

| 文档 | 负责内容 | 性质 |
| --- | --- | --- |
| [../README.md](../README.md) | 产品简介与截图、本地开发、飞书应用配置 | 说明 |
| [../AGENTS.md](../AGENTS.md) | 工程规则、安全边界、验证命令 | 规则 |
| [writing.md](writing.md) | 写作规范与术语表 | 规则 |
| [project-map.html](project-map.html) | 整体架构、关键概念、消息流程、代码目录（浏览器打开） | 说明 |
| [development.md](development.md) | 功能实现方式与设计取舍 | 说明 |
| [database.html](database.html) | 数据表结构与关联（浏览器打开） | 参考 |
| [deployment.md](deployment.md) | 安装、升级、退回、备份与发布新版本 | 步骤 |
| [sandbox-template.md](sandbox-template.md) | 沙箱模板构建 | 步骤 |
| [redesign.md](redesign.md) | 正式版之前的设计改造：每一步的目标、规则和进度（全部完成后删除） | 方案 |
| [production-plan.md](production-plan.md) | 部署方面还没做的事和决定不做的事：沙箱模板发布、可观测性、零中断升级（条目落地后移入负责的文档） | 方案 |
| [../apps/server/README.md](../apps/server/README.md) | 服务端 CLI 子命令、数据库补充与模型协议 | 参考 |
| [../testenv/README.md](../testenv/README.md) | 测试企业「青岫」：模拟企业系统的部署、数据与接入方式 | 步骤 |
| [../testenv/eval/README.md](../testenv/eval/README.md) | 测试企业上的评测集：拍快照、准备、跑题与成绩表 | 步骤 |
| [../testenv/findings.md](../testenv/findings.md) | 在测试企业里发现的问题与改进方向 | 说明 |

## 维护补充

- 加迁移时，同步更新 `database.html` 的 `TABLES`（新表同时加入 `LAYOUT` 并更新表总数）。
- 文档不写具体服务器地址、账号和凭据；这类信息放在本机 `.notes/`（不提交）。
- README 的图片放在 `images/`，用 WebP（宽 2560 px，单张不超过 300 KB）。仓库公开，截图里只能出现模拟数据（例如全景页的「演示」模式），不出现真实成员、会话和服务器地址。
