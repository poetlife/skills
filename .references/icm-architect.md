# 外部参考：icm-architect（Interpretable Context Methodology）

- **参考仓库**：[RinDig/icm-architect](https://github.com/RinDig/icm-architect)（MIT License）
- **理论来源**：*Interpretable Context Methodology: Folder Structure as Agent Architecture*（Van Clief & McDermott, [arXiv:2603.16021](https://arxiv.org/abs/2603.16021)）

## 为什么参考它

`icm-architect` 提出将**文件系统目录结构本身作为 Agent 协作架构**：用精简入口文件做路由、按需加载上下文、区分稳定规范（Factory）与运行产物（Product）、以唯一信源（SSOT）避免事实漂移，并在每一步设置门禁检查。这与本 `harness` 技能面向软件工程项目构建「入口索引 + 现态契约 + 索引库 + 自动化验证闭环」的设计哲学高度一致。

## 本项目吸收并落地的做法

`harness` 并非照搬 ICM，而是将其中最契合软件仓库治理的三项机制吸收并本土化到现有体系中：

| 参考来源（`icm-architect`） | 本项目吸收后的形态 | 落位文件 |
|---|---|---|
| **冷启动 Walk Test（无记忆走查）**：模拟零记忆 Agent 从根目录出发，校验能否在极少读取内定位入口、是否出现路由夹带正文或事实重复 | **初始化/补全/迁移收尾走查**：在骨架落地后执行五项冷启动自检（两跳定位、路由与正文分离、唯一信源、链接与索引闭环、验证命令可执行），不通过时改结构而非在入口补说明 | [harness/references/init.md](../harness/references/init.md)（第四步） |
| **文档断链校验脚本（`_tools/links.py`）**：用零依赖脚本校验工作空间内所有相对路径链接与输入路径可解析 | **L0 文档断链与索引一致性门禁脚本**：内置零依赖 Python 脚本 [check_docs.py](../harness/scripts/check_docs.py)（含空扫描保护、`--json` 输出与四条硬规则：`docs/broken-link`、`docs/registry-orphan`、`docs/entry-leaks-record`、`docs/entry-bloat`），供目标项目复制到 `scripts/check_docs.py` 并接入 `make lint` / `make check` | [harness/scripts/check_docs.py](../harness/scripts/check_docs.py)、[harness/references/static-checks.md](../harness/references/static-checks.md)（第 2、5、6 节）、[.tests/test_harness_check_docs.py](../.tests/test_harness_check_docs.py) |
| **Restructure 模式（盘点 → 五类分类 → 引用排查 → 迁移表审批）**：改造杂乱存量目录前先只读盘点、排查内外引用并获批再迁移 | **老项目存量文档整理流程**：当已有项目文档杂乱、重复或混杂过程流水时，按「盘点 → 五类角色映射到 harness 文档边界 → 排查内外引用 → 迁移映射表确认 → 迁移后 Walk Test」执行，避免误删活跃引用 | [harness/references/init.md](../harness/references/init.md)（存量文档整理） |

## 刻意未采用的部分（边界差异）

- **不采用编号流水线目录（`01_` / `02_`）与单步 `check.md`**：ICM 面向顺序执行的知识工作流（如内容生产、文献整理），用编号目录和状态文件承载进度；`harness` 面向长期演进的软件代码仓库，状态由**现态契约 + Git 历史 + `project-stage` + 可执行测试/eval + telemetry 进化 registry** 承载。
- **不强制多入口一行指针**：ICM 约定统一用 `AGENTS.md` 存正文、其他工具入口放一行指针；`harness` 仍按项目主用 AI 工具生成单一 `<AI_ENTRY>.md`（`CODEBUDDY.md` / `CLAUDE.md` / `AGENTS.md`），避免在单工具团队里多维护空壳指针文件。
