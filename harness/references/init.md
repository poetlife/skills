# 初始化与补全项目骨架流程

本 reference 定义新项目初始化与已有项目骨架补全的完整操作步骤。仅在需要搭建或补全项目骨架时读取。

你的任务是按照用户的习惯，为项目搭建或补全骨架，让用户可以立即开始开发。**项目可能是全新的，也可能是已有项目**——两种情况都需要支持。

## 第一步：收集信息 & 感知现状

如果用户没有提供足够信息，先询问：

1. **项目名称**（目录名）
2. **技术栈**（Java/Spring Boot、Node.js/TypeScript、Python、前端框架等）
3. **项目类型**（REST API、Web 应用、CLI 工具、库/SDK 等）
4. **目标目录**（默认当前目录）
5. **AI 工具**（用于确定项目入口文件名，见下方规则）
6. **项目阶段**（`project-stage`）。取值与默认规则见 [项目阶段](../SKILL.md#项目阶段)
7. **领域架构画像（可选，可多选叠加）**：通用项目（默认）/ 高性能后台 / 游戏高性能 DS（有状态场景服）

**已有项目的处理原则**：若目标目录已存在项目（有代码、配置或部分文档），先用 Glob/Read 扫描现状，识别哪些 harness 约定文件已存在、哪些缺失，然后**只补充缺失部分，不覆盖已有内容**。

**项目入口文件名规则**（按优先级检测当前环境）：

| AI 工具 | 入口文件 |
|---------|---------|
| CodeBuddy Code | `CODEBUDDY.md` |
| Claude Code | `CLAUDE.md` |
| OpenAI Codex CLI | `AGENTS.md` |

若当前对话环境可以判断 AI 工具，直接使用对应文件名；否则询问用户，默认使用 `CODEBUDDY.md`。

如果用户已经提供了足够的上下文，直接开始，不要过度询问。

### 存量文档整理（老项目文档杂乱时）

当已有项目不仅缺少 harness 约定文件，而且既有文档分散、重复、命名混乱或混杂过程记录时，不直接强删或原地覆写，按以下五步先理顺再补全：

1. **只读盘点**：列出全量文档树，记录每份文件的用途与最后修改时间；本步不移动、不删除任何文件。
2. **五类角色归类**（映射到 harness 的「现态 vs 索引库」边界）：
   - **入口/索引（Catalog）**：项目导航与目录类文件 → 汇入 `<AI_ENTRY>.md` 或对应 `registry.md`；
   - **现态契约（Contract）**：架构、接口、测试、可观测性等有效约束 → 迁入 `docs/design/`、`docs/evaluation.md`、`docs/observability.md`、`docs/testing.md`、`docs/ssot-registry.md`；
   - **稳定规范/模板（Factory）**：跨迭代复用的编码规范、检查规则与模板 → 归入对应规范文档或模板目录；
   - **运行/过程产物（Product）**：排障结论提炼后入 `docs/debugging/records/`、周期快照入 `docs/evolution/reports/`；一次性实施计划、验收流水、临时 `.log` 不常驻 `docs/`；
   - **失效/重复（Dead）**：已被替代或重复拷贝的旧文档 → 确认无活跃引用后删除（交给 Git 留档）或按项目要求暂移归档。
3. **排查内外引用**：迁出或删除任何文件前，检查仓库内 Markdown 链接、脚本/CI/配置文件里的硬编码路径及符号链接；对于仓库外部消费者（其他仓库、定时任务、外部文档链接等），向用户确认。存在活跃引用时，保持原位或在同一变更中同步更新全部引用。
4. **迁移映射表确认**：向用户展示「原路径 → 目标路径 → 角色 → 发现的引用」清单，获批后再执行迁移（在大小写不敏感文件系统上注意规避同名大小写覆盖）。
5. **走查验收**：迁移与补全完成后执行下方的 [第四步：冷启动 Walk Test](#第四步冷启动-walk-test无记忆走查)。

## 第二步：创建或补全目录结构

**新项目**：完整创建以下约定文件和目录结构。

**已有项目**：只创建缺失的文件/目录；已存在的文件不覆盖，但可在用户明确要求时更新。

harness 只负责创建以下约定文件，其余目录结构由语言 reference 决定：

```
<project-name>/
├── docs/
│   ├── design/               # 功能/模块设计文档（spec）与验证目标契约，初始为空目录
│   ├── debugging/
│   │   ├── registry.md       # 应用 templates/debugging-registry.md 生成
│   │   └── records/          # 历史排障记录，初始为空目录
│   ├── evolution/
│   │   ├── registry.md       # 应用 templates/evolution-registry.md 生成
│   │   └── reports/          # 周期分析快照，初始为空目录
│   ├── evaluation.md         # 应用 templates/evaluation.md 生成（验证与评测总览及运行入口）
│   ├── observability.md      # 应用 templates/observability.md 生成
│   ├── testing.md            # 应用 templates/testing.md 生成（单元测试指南）
│   └── ssot-registry.md      # 应用 templates/ssot-registry.md 生成
├── scripts/
│   └── check_docs.py         # 复制自 harness/scripts/check_docs.py（零依赖文档断链与索引一致性门禁）
├── <AI_ENTRY>.md             # 应用 templates/ai-entry.md 生成（CODEBUDDY.md / CLAUDE.md / AGENTS.md）
└── README.md                 # 应用 templates/README.md 生成
```

> 程序化验证资产优先复用项目既有的单测/集成/E2E 目录；当项目需要独立的评测集、黑盒脚本或运行期验证脚本时，按需建立 `evals/` 目录并在 `docs/evaluation.md` 中索引。

根据用户选择的技术栈，读取对应 reference 文件获取详细目录结构、L0 静态门禁与配置规范：

| 技术栈 | Reference 文件 |
|--------|---------------|
| Go | [go.md](go.md) |
| Node.js / TypeScript | [node-typescript.md](node-typescript.md) |
| Python | [python.md](python.md) |

若项目属于高并发后台或游戏有状态场景服，在语言栈规范之上按需叠加对应**领域架构画像**（可多选组合）：

| 架构画像 | Reference 文件 | 覆盖重点 |
|----------|---------------|----------|
| 高性能后台 | [profile-high-perf-backend.md](profile-high-perf-backend.md) | DB 事务与防 N+1 放大、Redis 集群与共享缓存、无状态横向扩展、平滑零空窗 DDL |
| 游戏高性能 DS | [profile-game-ds.md](profile-game-ds.md) | 帧热路径零遥测/零分配、FFI 单向非阻塞、双维有界队列与配额退还、探针看门狗、首因断连锁存、确定性回放与故障注入 |

静态门禁、G0→G3 落位漏斗、自定义检查器、并行耗时预算元门禁与生成物一致性规范统一见 [static-checks.md](static-checks.md)。

## 第三步：生成基础配置文件

**`README.md`** — 应用 [../templates/README.md](../templates/README.md)，填写项目名称和简介。

### 代码规范配置

各语言的代码规范配置详见对应 reference 文件，此处不重复。

### 文档体系（必须生成）

#### `<AI_ENTRY>.md` — 项目入口与文档索引

优先使用对应 AI 工具自带的初始化命令生成此文件。仅在工具不支持时，才应用 [../templates/ai-entry.md](../templates/ai-entry.md) 生成，文件名由第一步确定的 AI 工具决定。

无论入口文件由工具命令生成还是由模板生成，都必须含有「项目阶段」一节，且只写入 [项目阶段](../SKILL.md#项目阶段) 确定的那一个取值及其规则。文件已存在时：没有该节就追加，已有该节则保留原取值，除非用户本次明确要改。入口里若还列着未选中的取值，删到只剩当前这一档。

#### `docs/ssot-registry.md` — SSOT 注册表

应用 [../templates/ssot-registry.md](../templates/ssot-registry.md) 生成，初始为空表。每当抽取公共入口时在此登记一行。

#### `docs/debugging/records/` — 历史排障记录

初始为空目录。属于按需检索的 case 库：每次排查完问题后，以 `<YYYY-MM-DD>-<症状简述>.md` 命名，应用 [../templates/debugging-record.md](../templates/debugging-record.md) 生成简短记录，并在 `docs/debugging/registry.md` 表格中补登一行（严格保持表格格式，不把单篇 record 加入 `<AI_ENTRY>.md` 的主文档索引）。

**查问题前必须先检索 [`docs/debugging/registry.md`](../templates/debugging-registry.md)**，确认是否有同质症状的既有结论——同一个症状不应在仓库里出现两套排查结论（SSOT 原则的延伸）。

#### `docs/evolution/` — 持续进化记录

应用 [../templates/evolution-registry.md](../templates/evolution-registry.md) 生成 `registry.md`，`reports/` 初始为空。周期分析应用 [../templates/evolution-report.md](../templates/evolution-report.md)，创建需求/缺陷草稿时应用 [../templates/evolution-work-item.md](../templates/evolution-work-item.md)。registry 是候选项状态、外部工作项链接和验证结论的唯一信源；报告是按周期生成的不可变证据快照。具体执行协议见 [evolution.md](evolution.md)。

#### `docs/observability.md` — 可观测性基础设施总览

应用 [../templates/observability.md](../templates/observability.md) 生成，按技术栈替换日志框架占位符：

| 技术栈 | 日志框架 |
|--------|---------|
| Go | log/slog 或 zap |
| Node.js / TypeScript | pino |
| Python | loguru |

#### `docs/evaluation.md` — 验证与评测总览

应用 [../templates/evaluation.md](../templates/evaluation.md) 生成 `docs/evaluation.md`，将本项目实际采用的验证载体（单测、集成测试、黑盒/E2E、或按需建立的 `evals/` 评测与运行期脚本）及其运行命令登记于此。具体执行协议见 [evaluation.md](evaluation.md)。

#### `docs/testing.md` — 单元测试指南

应用 [../templates/testing.md](../templates/testing.md) 生成，填写实际的运行命令。关注如何写好单元测试（它本身是 L1 程序化验证的重要载体之一）。

#### `docs/design/<module>.md` — 功能/模块设计文档（spec）

按稳定业务域/子系统建文件（不为单次评审、修复批次或零散小补丁单开文件）。应用 [../templates/design.md](../templates/design.md) 生成，遵循其中的唯一信源与现态原则——更新一律就地改写现态，不堆叠批次流水，废弃文档直接删除交给 Git 留档。

模块可以渐进式拆分：当一个 spec 文件过大、职责不清晰时，拆成子模块目录：

```
docs/design/
├── auth.md               # 小模块，单文件即可
└── order/                # 大模块，拆成子模块
    ├── README.md          # 模块总览：边界、子模块划分、依赖关系
    ├── checkout.md        # 子模块 spec
    └── payment.md         # 子模块 spec
```

拆分时机：单个 spec 文件超过 1000 行，或模块内出现明显独立的子职责，就应考虑拆分。`README.md` 作为父模块总览，只描述整体边界和子模块划分，不重复子模块的细节。

## 第四步：冷启动 Walk Test（无记忆走查）

初始化、增量补全或存量文档整理完成后，模拟一个**零记忆 Agent** 从仓库根目录冷启动走查，逐项确认：

1. **两跳定位**：从 `<AI_ENTRY>.md` 出发，能否在入口文件 + 最多 2 次读取内回答「项目是什么、当前 `project-stage` 是哪一档、设计 / 验证 / 审查 / 排障 / 进化各自去哪看」？
2. **路由与正文分离**：`<AI_ENTRY>.md` 和各 `registry.md` 是否保持精简导航，未夹带单篇排障细节、批次流水或大段规范正文？
3. **唯一信源**：同一条契约或规范是否在多处重复拷贝？若有，保留唯一信源，其余改为相对链接。
4. **链接与索引闭环（可执行校验）**：运行 `python3 scripts/check_docs.py`（返回退出码 `0`），确认 `<AI_ENTRY>.md` 与 `docs/` 内所有相对链接可解析、`docs/debugging/records/` 与 `docs/evolution/reports/` 无漏登记孤儿文件、入口文件未泄露单篇记录且未超行数上限。
5. **验证入口可执行**：`docs/evaluation.md` 与 `docs/testing.md` 登记的命令是否指向真实存在的脚本或构建目标？

走查发现问题时，**直接调整结构**（拆文件、补链接、删重复），不要通过在入口文件里追加解释文字来掩盖结构缺陷。
