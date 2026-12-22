# 形式化验证（TLA+ & Z3 SMT）

本 reference 定义项目可选叠加的**形式化验证门禁**，填补「L0 静态结构检查」与「L1 样例单测」之间的盲区——用数学全状态/全输入穷举替代人工挑样例，专打并发交错、崩溃恢复与全输入边界缺陷。

> **核心原则（按需启用，绝不滥用）**：形式化验证是高杠杆重武器，只用于**出事故后果不可逆、且样例单测难以穷举**的核心不变量；普通 CRUD、展示逻辑或简单分支留在 L1 单测/集成测试即可。

---

## 1. 选型边界：TLA+ vs Z3 SMT

| 维度 | TLA+（`kind: "tla"`） | Z3 SMT（`kind: "z3"`） |
|---|---|---|
| **专治哪类问题** | **多步骤并发交错、故障/崩溃恢复、租约围栏、分布式状态机协议**（如资产写边界、实例生命周期、Exactly-Once 调度器、整组转场交接） | **单步复杂规则在全输入域上的无反例数学证明**（如 RBAC 权限防放大/支配传递性、资金算术防溢出/舍入、时间窗/轮次取整边界碰撞） |
| **对准真源** | `docs/design/` 中的 **Mermaid 架构图 / 状态图** | `docs/design/` 契约 + **真实业务源码符号** |
| **正向通过判据** | TLC 全状态空间 `0 error` 且核心动作覆盖率均 `> 0` | 所有正向证明求解返回 `UNSAT`（不存在反例） |
| **放毒回归判据** | 故意去掉保护条件的 `Bug*.cfg` 必触发预期 `Invariant` 违背 | 故意去掉守卫条件的 `MUTATIONS` 必返回 `SAT` 反例 |

---

## 2. 目录结构与 `manifest.json` 契约

所有形式化模型统一收口在 `docs/formal/`，采用**按域自包含子目录**组织，由统一门禁脚本自动发现（禁止存在缺少 `manifest.json` 的孤立目录）：

```text
docs/formal/
├── README.md                  # 模型总目录（列出所有 TLA+/Z3 模型、对齐文档与运行命令）
├── <tla-topic>/               # TLA+ 模型目录
│   ├── manifest.json          # 声明 design_doc、diagram_anchor、diagram_actions、spec_cfg、mutations
│   ├── README.md              # 建模范围、抽象假设、不变量清单，并链接回 design_doc
│   ├── <Module>.tla           # TLA+ 主规格
│   ├── <Module>.cfg           # 正向配置
│   └── Bug1_<Name>.cfg        # 放毒回归配置（至少 1 个）
└── <z3-topic>/                # Z3 证明目录
    ├── manifest.json          # 声明 entry、design_doc、source_files、source_symbols、proofs、mutations
    ├── README.md              # 证明目标与放毒说明，并链接回 design_doc
    └── verify.py              # 导出 PROOFS 与 MUTATIONS 字典（每项返回 (ok, detail)）
```

### `manifest.json` 最小形态

**TLA+（`kind: "tla"`）**：

```json
{
  "kind": "tla",
  "module": "Lifecycle",
  "design_doc": "docs/design/lifecycle.md",
  "diagram_anchor": "## 状态图",
  "diagram_actions": ["Bind", "Drain", "Takeover"],
  "spec_cfg": "Lifecycle.cfg",
  "mutations": [
    {
      "cfg": "Bug1_TakeoverHealthy.cfg",
      "expected_invariant": "SingleActiveWriter"
    }
  ]
}
```

**Z3（`kind: "z3"`）**：

```json
{
  "kind": "z3",
  "entry": "verify.py",
  "design_doc": "docs/design/rbac.md",
  "source_files": ["services/auth/permissions.go"],
  "source_symbols": ["CanGrant", "ValidatePrivilegeChange"],
  "proofs": ["no_privilege_escalation"],
  "mutations": ["drop_actor_bound_guard"]
}
```

---

## 3. 防烂尾工程标准

传统形式化验证最容易死在“与代码脱节”、“模型写死永远绿灯”以及“把现实过度理想化为干净世界”。落地时必须同时配齐以下五道防线：

### 3.1 文档、图与源码符号双向防漂移
- **TLA+**：`design_doc` 必须存在、含 Mermaid 架构/状态图与 `diagram_anchor`、**反向链接** `docs/formal/<topic>`；`README.md` 链回 `design_doc`；`diagram_actions` 声明的所有动作必须在 `<Module>.tla` 中真实定义。
- **Z3**：`design_doc` ↔ `README.md` 双向互链；`source_files` 必须存在且 `source_symbols` 在真实源码中可匹配——业务代码重构改名或删函数时，门禁立即失败提醒同步模型。

### 3.2 正反双验 + 动作覆盖率 > 0（Formal Mutation 防假绿）
- **核心动作覆盖率检查（TLA+）**：TLC 必须以 `-coverage 1` 运行，若 `diagram_actions` 中任一动作命中次数为 `0`（死分支或前置条件写死），门禁直接报错。
- **强制放毒回归（TLA+ & Z3）**：每个模型 `manifest.json` 必须至少声明 1 条放毒用例（`mutations` 不能为空）——去掉关键守卫后，TLA+ 必须精确报 `Error: Invariant <expected_invariant> is violated.`，Z3 必须返回 `SAT` 反例；且 Z3 `verify.py` 导出的 `PROOFS`/`MUTATIONS` 键集合必须与 `manifest.json` 严格一致。

### 3.3 快慢双速门禁（复用内置零依赖脚本）
直接复制 harness 内置脚本 [`../scripts/formal_check.py`](../scripts/formal_check.py) 到目标项目 `scripts/formal_check.py`：

- **快轨（零外部依赖，纳入日常 `make check`）**：
  ```bash
  python3 scripts/formal_check.py --root . --docs-only --json
  ```
  仅依赖 Python 3 标准库，毫秒级校验全部模型的 `manifest.json`、孤立目录、Mermaid 图锚点、双向链接与源码符号对齐。
- **完整轨（TLC / Z3 求解，纳入 CI 与关键改动提交前）**：
  ```bash
  # 全量运行（本地无 Java/Z3 时优雅跳过求解，仍校验文档与符号对齐）
  python3 scripts/formal_check.py --root .

  # CI 强阻断模式（缺失求解器直接失败）
  python3 scripts/formal_check.py --root . --kind tla --require-tlc --download-tlc
  python3 scripts/formal_check.py --root . --kind z3 --require-z3
  ```
  `--download-tlc` 会将 `tla2tools.jar` 缓存至 `~/.cache/harness/tla2tools.jar`（或通过 `TLA2TOOLS_JAR` 环境变量指定），不写入 git 仓库。

### 3.4 反例 → L1 业务回归闭环
模型与实现分属两层抽象，仅修好模型或仅修好代码都会再次漂移：
- 每当 TLA+ 或 Z3 发现一条真实反例并修复业务源码后，**必须将反例对应的具体边界/交错场景同步沉淀为一条 L1 回归单测**（见 [evaluation.md](evaluation.md)）；
- 同时把该缺陷模式保留为模型中的 1 条**放毒回归用例**（`Bug*.cfg` / `MUTATIONS`），防止后续改动重新引入同类问题。

### 3.5 TLA+ 防“干净世界失真”五项必建维度
即使 TLA+ 主规格全绿且放毒回归通过，若模型把现实中的“脏世界”维度过度理想化（Model-Code Gap），缺陷仍会穿透上线。在采信一次绿灯 TLC 运行前，凡适用以下五项维度的协议**必须显式建进状态空间**（不适用项须在模型 `README.md` 的抽象假设中写明理由）：

1. **错误三分法（Error Taxonomy）**：显式建模「不确定失败（超时 / `503` / 断连）」与「未落墓碑的泛化业务错误」，不得把下游返回理想化为二元「成功 / 确定拒收」——防止上游把未知结果或可恢复校验错误判为终态拒收而触发错误退回/补偿（Abort）；
2. **真实数据库隔离级别（DB Isolation Semantics）**：在 `READ COMMITTED` 下显式区分**无锁 MVCC 快照读**（看不到其他事务未提交的 X 锁写）与**阻塞锁读**（`SELECT ... FOR SHARE/UPDATE`），防止两表读写偏斜（Write Skew）在“隐式可串行化”的模型中被掩盖；
3. **时间与清理动作（Time, Prune & Late Replay）**：把回执/状态表 TTL 清理（`Prune`）、租约过期（`LeaseExpire`）及清理后的迟到历史重放作为显式 Action 建进状态空间，不得假设历史记录永久留存；
4. **滚动发布混合版本（Rolling Upgrade Mixed Versions）**：当改动涉及回执格式、墓碑语义或状态表含义时，显式建模旧版本节点并发读取新版本写入（及回滚窗口双向兼容），防滚动/回滚期间语义误读触发资损；
5. **调度器活性独立建模（Scheduler Liveness & Starvation）**：对带并发槽位、批次上限、限速或事件唤醒的后台调度器（如 Outbox Dispatcher / Worker），除安全性（Safety）外须单独验证活性（Liveness），显式覆盖「丢唤醒停滞」与「新任务持续抢占导致过期老任务饿死」。

> **与真实实现验证的衔接**：TLA+ 脏世界模型无法替代真实数据库锁语义与跨服对抗演练；高危事务/跨服写协议应将本节建模与真实库并发交错测试、跨服对抗故障矩阵组合落地（详见 [evaluation.md](evaluation.md) 的高危写协议三层验证铁律，以及 [profile-high-perf-backend.md](profile-high-perf-backend.md) 的跨服务一致性约束）。
