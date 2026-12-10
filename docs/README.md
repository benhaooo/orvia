# 文档

项目文档和代码一起维护。HTML 文档是单个文件，用浏览器直接打开。

## 索引

| 文档 | 内容 | 性质 |
| --- | --- | --- |
| [../README.md](../README.md) | 产品是什么、本地开发、飞书应用配置。 | 说明 |
| [../AGENTS.md](../AGENTS.md) | 改代码时必须遵守的规则、验证命令。 | 规则 |
| [writing.md](writing.md) | 写作规范：通用规则、各类文字的要求、术语表。 | 规则 |
| [project-map.html](project-map.html) | 项目地图：整体架构、关键概念、数据模型概览、一条消息的处理过程、代码目录。先看这份。 | 说明 |
| [development.md](development.md) | 开发指南：各项功能具体怎么工作，为什么这样设计。 | 说明 |
| [database.html](database.html) | 数据表关系图：每张表的用途、字段，表之间的关联。 | 参考 |
| [deployment.md](deployment.md) | 部署：组成、配置、首次部署、升级、回滚。 | 步骤 |
| [sandbox-template.md](sandbox-template.md) | 沙箱模板构建：构建新模板并添加为规格。 | 步骤 |
| [../apps/server/README.md](../apps/server/README.md) | 服务端：运行、命令、构建和测试、数据库操作、模型配置。 | 参考 |

规则以 `AGENTS.md` 和 `writing.md` 为准。其他文档描述现状，和代码不一致时以代码为准。

## 每类内容写在哪里

每类内容只写在一个文档中。其他文档需要时，链接过去，不复制。

| 内容 | 位置 |
| --- | --- |
| 必须遵守的规则 | `AGENTS.md` |
| 写作规则、术语 | `writing.md` |
| 整体架构、关键概念、代码目录 | `project-map.html` |
| 功能的工作方式和设计原因 | `development.md` |
| 表和字段 | `database.html` |
| 运行、命令、配置项 | `apps/server/README.md` |
| 本地开发、飞书应用配置 | 仓库根目录 `README.md` |
| 部署和升级步骤 | `deployment.md` |
| 其他操作步骤 | `docs/` 中单独的文档，一类操作一份 |

## 维护

- 文档按 [writing.md](writing.md) 写。
- 文档和代码在同一次改动中更新：
  - 加了迁移：更新 `database.html`。改脚本中的 `TABLES`，新表还要加进 `LAYOUT` 的某一列，并写上中文名和用途。
  - 架构、模块或关键流程变了：更新 `project-map.html` 和 `development.md` 的对应部分。
- 新文档放在 `docs/` 中，并在「索引」中加一行。
- 文档中不写具体服务器的地址、账号和凭据。这些信息放在本机的 `.notes/` 中（不提交）。
