# AGENTS.md

This file provides guidance to AI coding agents when working with code in this repository.

## Repository Overview

Personal global skills repository located at `~/.config/neo-codebuddy/skills/`, following the Agent Skills (`SKILL.md`) format for use across AI coding agents (CodeBuddy Code, Claude Code, Codex CLI, etc.).

## Structure

All **non-hidden** top-level directories are skills; repository-level tooling, tests, and provenance docs use **dot-prefixed** directories so they are never mistaken for skills:

```
.
├── <skill-name>/
│   ├── SKILL.md          # Skill entry (YAML frontmatter + Markdown instructions)
│   ├── references/       # Optional: on-demand reference docs
│   ├── templates/        # Optional: copyable templates
│   └── scripts/          # Optional: executable helper/gate scripts
├── .scripts/             # Repo-level checks (e.g. check_skill_redlines.py)
├── .tests/               # Pytest test suite (run via: pytest -q .tests)
├── .references/          # Repo-level design references & provenance (not loaded by skills)
├── .githooks/            # Git hooks (pre-commit runs redlines & tests)
├── update-upstream.sh    # Syncs upstream skills from anthropics/skills
└── AGENTS.md             # This file
```

## Skill File Format

Skills use YAML frontmatter followed by Markdown content (enforced by `.scripts/check_skill_redlines.py`: `name` must be kebab-case matching directory name; `description` ≤ 300 chars / 120 tokens; body ≤ 300 lines / 3000 tokens; all local relative links must resolve):

```markdown
---
name: skill-name                  # Required; kebab-case, must match directory name
description: ...                  # Required; shown to AI for auto-selection
allowed-tools: Read, Write, Bash  # Optional; comma-separated tool whitelist
context: fork                     # Optional; run in isolated subagent
agent: Explore                    # Optional; only valid with context: fork
user-invocable: false             # Optional; hide from / menu
disable-model-invocation: true    # Optional; prevent auto-trigger by AI
---

# Skill instructions...
```

## Available Skills

### `add-user-memory`

Appends entries to the `## 用户指定记忆` section in the project-level memory file. Supports multi-tool environments:

| Tool | Memory File |
|------|------------|
| CodeBuddy Code | `CODEBUDDY.md` |
| Claude Code | `CLAUDE.md` |
| OpenAI Codex CLI | `AGENTS.md` |

Detection order: `CODEBUDDY.md` → `CLAUDE.md` → `AGENTS.md` → create `CODEBUDDY.md` by default.

**Key constraint**: Existing entries in `## 用户指定记忆` are user-owned. Appending new entries requires no confirmation; modifying or deleting existing entries requires explicit user approval.

Triggered by: "记住……", "帮我记录……", `/add-user-memory <content>`, or `$ARGUMENTS`.

### `harness`

为项目搭建或修改骨架，并维护设计（含写 spec 前与实现中途的复杂度-价值确认）、审查（review，覆盖方案、代码实现与修理准确性，含先审复杂度-价值比再审现态正交性与完备性、实现复杂度反向刹车，高风险改动叠加独立审计，核心 spec/规范重写后做零上下文场景盲测，周期窗口审查由 evolution 触发）、需求验证（evaluation，含高危写协议三层验证铁律与跨语言差分对拍测试，按需叠加 TLA+/Z3 形式化验证与脏世界五维建模、内置零依赖对齐/正反双验脚本 `harness/scripts/formal_check.py`）、G0→G3 分级门禁与 L0 静态护栏（含 G0 非法状态不可表达、抗多副本熵增三级等价机制、内置零依赖文档断链/反引号花括号路径展开与索引一致性脚本 `harness/scripts/check_docs.py`、声明式 BC/模块活地图、同进程跨 BC 隔离、表归属 MECE 与零伪推导程序化视图、横向生命周期完备性门禁、反结构性 slop 检查、并行耗时预算元门禁与 AI 豁免增量审计）、排障（含止补丁/深层归因检查）、可观测性与双轨持续进化（运行期数据 + 四合一 `daily-fix-gate-review`、反补丁结构减法审查与“五大第一性原理支柱”个案升维方法论）体系——支持全新项目初始化、已有项目增量补全、老项目存量文档整理（五类归类 + 引用排查）及冷启动 Walk Test 验收。包含贯穿全生命周期的程序化验证与审查工作流（按 `project-stage` 演进）。

支持技术栈：Go、Node.js/TypeScript、Python；支持可叠加领域架构画像：高性能后台（`profile-high-perf-backend.md`，含 Strategic DDD + Modular Monolith / Pragmatic Hexagonal / Transaction Script + Functional Core, Imperative Shell 三正交架构定位、BC 定界四判据、分布式事务理论、标准模式选型、子事务屏障、Strict 2PL 锁序、最小强不变式边界与数据代数对齐）、游戏高性能 DS（`profile-game-ds.md`）（详见 `harness/references/`），并内置可编译 Go 参考工程与工具骨架（`harness/examples/`）。

Triggered by: "初始化项目"、"起一个架子"、"帮我搭个新项目"、"修改项目骨架"、"更新 harness"、"定义验证目标"、"形式化验收"、"搭建 eval"、"审查方案"、"审查实现"、"审查修理"、"独立审计"、"进化分析"、"harness"、"scaffold"、"init project"、"补全项目骨架".

### `goal-to-prompt`

提供写入与检索使用两个入口：每类事情保存一份记录，包含不同条件下的处理方案、选择规则、关键流程与 AI 提示词；使用时按当前输入选方案。记录可复用做法及个人经验，不管理单次项目进度。默认目录为 `~/.local/share/goal-to-prompt`，支持持久配置及本次目录覆盖。

Triggered by: “记下这件事怎么做”、“简单情况用这个，复杂情况用那个”、“找以前的处理方案”、“这个素材该用哪种方案”、`/goal-to-prompt`。

### `skill-creator` *(upstream)*

Synced from `anthropics/skills` via `./update-upstream.sh`. Guides creating, testing, benchmarking, and optimizing skills. Excluded from local redline checks by default (pass `--include-upstream` to include).

## Adding / Modifying Skills

1. Create a directory at repo root: `<skill-name>/` with `SKILL.md` (and optional `references/`, `templates/`, `scripts/`)
2. Run redline check: `python3 .scripts/check_skill_redlines.py` (enforced automatically by `.githooks/pre-commit`; after fresh clone run `git config core.hooksPath .githooks`)
3. If modifying checkers or tests, run `pytest -q .tests`
4. Update `## Available Skills` above and commit to git

## 用户指定记忆

> **重要约束**：本节内容由用户人工维护。AI 在修改、删除或重组本节任何内容之前，**必须先征得用户明确同意**。未经用户许可，不得擅自变更此处的任何条目。

- 创建新 skill 或修改 skill 功能后，需要在 CODEBUDDY.md 的 `## Available Skills` 节中同步更新对应说明
- 非显式说明，不允许生成任何新的文档
