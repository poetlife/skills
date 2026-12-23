# 架构画像：高性能后台（High-Performance Backend）

本 reference 是可叠加在任意语言栈（Go / Node.js / Python 等）之上的**高性能后台架构画像**，面向高并发微服务、资金/账本、交易、社交与实时在线后台项目。初始化或补全项目时，与对应语言规范及 [static-checks.md](static-checks.md) 组合使用。

> **落位顺序**：遵循 [static-checks.md](static-checks.md#2-规矩到门禁的四级成熟度漏斗g0--g3) 的 **G0（类型系统）→ G1（L0 静态门禁）→ G2（L1 运行期预算探针单测）→ G3（运行期 Trace/Evolution 巡检）** 漏斗，优先用低成本、零误报层级锁死规矩。

---

## 1. 架构参考模型与 Strategic DDD 定界

### 1.1 三正交维度架构定位（统一标准术语，禁自造模糊词）

本画像采用三组互不重叠的标准架构范式正交组合：

- **横向切分**：**Strategic DDD**（Bounded Context + Context Map + `Core` / `Supporting` / `Generic` 子域分诊）+ **Modular Monolith**——按业务语言、生命周期与强一致边界划分逻辑 BC；物理部署不必强求 `1 Service = 1 BC`，允许多个平级 BC 共进程部署，但**跨 BC 严禁共享表、严禁互访对方 `repo`、严禁共用本地 ACID 事务**；同一 BC 内部按业务主题划 **Module（模块）**，共享统一语言并允许在同一锁序下协同本地事务。
- **纵向隔离**：**Pragmatic Hexagonal Architecture（Ports & Adapters）**——`ingress`（入站适配器）→ `service`/`entity`（应用与领域核心）→ `repo/*/api.go`（零驱动出站端口）→ `persist`/`memory`/`peers`（出站适配器，由启动期 DI 装配）。允许两处务实简化：出站端口集中收口在 `repo/*/api.go`（防多子包重复手抄镜像接口），内网 RPC 契约直挂 `service`（省去无意义 DTO 拷贝，仅对公网 HTTP 设 `ingress` 适配器）。
- **内核与一致性实现**：**Transaction Script**（*PoEAA* 用例过程式编排）+ **Functional Core, Imperative Shell**（复杂数值计算、权限判定与状态转移收口为无 I/O 纯函数，外层 `service` 只管事务与 I/O 壳）+ **Narrow DAO**（窄关系型读写，拒绝整聚合全量加载/覆写）+ **Strict 2PL（Global Lock Ordering）** / **Transactional Outbox** / **Saga**。

### 1.2 Bounded Context 定界四判据（设计期先过四关）

新增模块、表或拆分存量巨仓前，按以下四条硬判据确定边界归属：

1. **数据生命周期轴**：永久、赛季、周期清档、单局内存等不同生命周期的数据，原则上不共 BC、不共享表、不混入同一大 `entity` struct。
2. **强一致不变式与事务边界轴**：去掉本地 ACID 事务会直接导致资金不守恒或资产双归属 → 归入**同 BC 内不同 Module** 并纳入同一 `LockRank` 锁序；允许秒级最终一致或失败可重试/只告警 → **切出独立 BC**，改用 Transactional Outbox / Saga / 窄端口交互。
3. **统一语言与变更驱动力轴**：同名概念语义分叉，或变更驱动方隔离（如核心玩法 vs 商业化计费 vs 运维/反外挂）→ 划为独立 BC，边界处仅通过窄 DTO/Port 通信。
4. **战略分诊（控制工程投入）**：**Core**（账本、核心交易/托管、状态机）配全套锁序、回执、形式化与对抗验证；**Supporting**（常规业务域/运营活动/监控）守住表归属 MECE + 清晰事务脚本；**Generic**（邮件、红点、白名单、通道适配）保持纯 CRUD/投影，**严禁对通用 CRUD 过度领域建模**。

### 1.3 架构层消灭不必要的分布式事务（最高优先级）

处理强耦合资金、库存与排他资产的第一原则不是“设计更好的分布式事务”，而是**从数据归属上消灭分布式事务**：

- 将强耦合的资金账户、库存扣减与排他资产收口在同一数据库或**单一复式账本**中，利用原生两阶段挂账/托管账户（`pending → post / void + timeout`，如 TigerBeetle、Formance Ledger 或统一账本模式），在单库本地 ACID 内解决所有守恒与并发互斥；
- **严禁仅因“微服务边界洁癖”把强耦合资金或排他资产拆分到两个独立数据库**，人为引入网络不确定性与跨库补偿复杂度。

### 1.4 单库写路径后果阶梯（默认停在最低一级）

本地存储是否开事务、是否挂幂等回执，**只由「这次写出错时业务最坏后果」决定**，按三级阶梯默认停在最低一级：

| 写路径层级 | 适用业务后果 | 推荐写法 | 典型场景 |
|---|---|---|---|
| **单条原子 SQL（默认）** | 重复执行结果相同（覆盖写/单调跃迁）或运维可重试修正 | 单条带前置条件的原子 SQL（`UPDATE ... WHERE`、`INSERT ... ON DUPLICATE KEY UPDATE`、唯一键撞 `1062` 回查）；**零事务、零回执** | 配置/资料覆写、单调状态推进、低频运维操作、追加日志/私信 |
| **多步无事务 + 自愈收敛** | 跨分片或非核心资产；中途失败留下极低概率残渣，可由唯一键裁决、下次访问或巡检自愈 | 拆为多条单 SQL 按「先占位后生效」顺序推进，并在设计文档写明残渣收敛路径；**不为极低概率可自愈中间态强上跨表/跨分片事务** | 账号注册（关联表唯一键裁决 + 输家清孤儿）、配额激活（先抢配额再激活 + 冲突回补）、改密踢会话 |
| **本地 ACID 短事务 + 幂等回执（显式举证）** | 资产双花/复制/双归属、排他资源双占或严格顺序游标漏号 | 同分片短事务 + 必要门禁锁 + 幂等回执（在线实时排他态优先原生 Redis，不占关系库事务） | 复式账本过账、资产归属转移、资金托管/拍卖冻结、任务租约抢占 |

补充铁律：

- **轻分支不得顺带入事务**：同一入口仅部分分支涉及硬不变量时，轻分支（如拒绝操作、无副作用直写）必须拆回单条原子 SQL，不得因共用分发函数被卷入事务。
- **封装器展开式统一事务台账**：静态扫描将事务与幂等封装器展开到具体业务写入口，与统一事务台账（如 `docs/storage/mysql-tx.md`）双向一致，且每条入口须写明**去掉事务后的具体事故形态**（泛写“原子提交/防并发”不构成理由）。

---

## 2. 分布式事务理论、标准模式选型与子事务屏障

### 2.1 基础理论与不可靠网络（NPC）

- **ACID vs CAP / BASE**：单机关系库提供 ACID；微服务独立分库在网络分区（P）常态下无法兼得高可用与强一致，绝大多数高并发跨域写遵循 BASE（基本可用、软状态、最终一致），核心守住**安全不变量**（绝不超发、双花或永久丢账）。
- **全局事务（Global Transaction）与分支事务（Branch Transaction）**：一次跨服务业务操作构成一个全局事务（由 `gid` 标识），拆分为落在各参与者本地库上的若干分支事务（由 `branch_id` 标识）；各分支在本地 ACID 短事务中独立提交，全局一致性靠协议编排而非跨网长锁实现。
- **NPC（Network Delay、Process Pause、Clock Skew）与三态结果**：网络延迟、GC/调度停顿与时钟漂移使任何跨网调用的真实结果必然是**三态**——成功、确定失败、**未知（Unknown）**。由此推导出**错误三分法**与全仓唯一的窄终止谓词 `CanSafelyAbort(err)`：
  1. **不确定失败（Unknown）**：超时、`503`/断连、以及**未落持久化屏障/墓碑的泛化校验或业务错** → **严禁触发反向补偿或 Abort**，只能查明状态或重试；
  2. **可恢复业务失败**：瞬时余额不足、冷却中、配额暂满等 → 非终态，不写入终态拒绝标记；
  3. **可安全终止的不可逆终态拒收（极窄白名单）**：仅限**单调不可逆门禁**（如结算周期已永久关闭、单据已达不可逆终态）或**下游已持久化落盘的拒绝屏障/墓碑（带线性化读围栏）**，全仓收口到单一 `CanSafelyAbort(err)` 谓词，除此以外一律按不确定失败处理。

### 2.2 标准分布式一致性模式选型矩阵（默认避免手搓协议）

| 模式 | 核心机制与一致性 | 适用场景 | 成熟基础设施 / 推荐落地 | 权衡与禁止项 |
|---|---|---|---|---|
| **单库本地 ACID / 托管账本** | 同库短事务或统一复式账本原生挂账（`pending → post / void + timeout`）；CP 强一致 | 强耦合资金、库存与排他资产（**最高优先，先架构消灭**） | TigerBeetle、Formance Ledger、统一账本模式 | 严禁仅因微服务边界洁癖将强耦合资金拆库 |
| **二阶段消息 / Outbox / CDC** | 本地事务与消息同库原子提交，后台/CDC 异步投递下游幂等消费；**二阶段消息（MSG）**先 `Prepare` 再做本地事务后 `Submit`，崩溃时协调器**回查本地事务提交态**决定推进或放弃（对比最大努力通知，保证不丢消息） | 不可逆单向跨域推进（**跨服务不可避免时的默认首选**） | **Debezium CDC Outbox**、**Watermill SQL Outbox**、**River**、**DTM MSG** | 无充分理由禁从零手写轮询 Outbox 分发器；禁无租约围栏的后台扫表推下游 |
| **SAGA** | 拆为正向分支 `T1…Tn` 与逆向补偿 `Cn…C1`，分支确定失败时逆序执行幂等补偿；无长锁高吞吐、中间态可见 | 主流微服务多步长流程、可补偿的跨域写编排 | **DTM** / **Seata** / Workflow 引擎 | 补偿必须幂等且最终成功；严禁各域手写 `*_sagas` 状态表 + 自制 reconcile 巡检循环 |
| **TCC（Try-Confirm-Cancel）** | `Try` 冻结/预留资源，`Confirm` 确认扣减（保证成功），`Cancel` 释放预留；无中间脏读、并发吞吐远高于 XA | 高并发资金/库存扣减且不允许中间态脏读、资源可建模冻结态 | **DTM** / **Seata** + 子事务屏障 | 禁把无法建模资源预留的普通接口硬套 TCC |
| **XA（数据库层 2PC）** | 协调器驱动数据库原生 `XA PREPARE` / `COMMIT` / `ROLLBACK`；CP 强一致、业务零侵入 | 低并发强一致、遗留库整合或对账敏感后台任务 | 关系库原生 XA + **DTM XA** / **Seata XA** | 准备期跨网长持行锁致高并发吞吐骤降且受 DB 版本限制；**高并发核心路径不用**（低并发强一致可用，不盲禁） |
| **Workflow / Durable Execution** | 以代码编写确定性编排，引擎持久化历史、定时唤醒与自动故障续跑 | 复杂多步、条件分支、长程批处理、定时或人工介入流程 | **Temporal**、**Restate**、库模式 **DBOS**（复用业务库）、**DTM Workflow** | 取代手写状态机表 + 后台扫表巡检 |

### 2.3 子事务乱序三异常与子事务屏障（Sub-Transaction Barrier）

在 NPC 延迟、重试与超时回滚并存的分布式环境下，分支事务必然面临三大经典乱序异常：

- **幂等（Idempotency）**：同一分支请求因超时重试被重复投递，业务至多生效一次；
- **空补偿（Empty Compensation）**：正向请求滞留或未到达时，协调器已下发逆向补偿（`Cancel`/`Compensate`），下游未执行正向却收到补偿；
- **悬挂（Hanging / Suspension）**：逆向补偿先执行完成，延迟滞留的正向请求（`Try`/`Action`）随后到达，若继续执行将造成资源永久锁定或泄漏。

**单表唯一键子事务屏障（如 DTM `dtm_barrier`）**：在参与者本地业务事务内，用单张屏障表及唯一索引 `(gid, branch_id, op)` 原子解决全部三类异常——

1. **正向分支（`Try` / `Action`）**：同事务内尝试插入 `(gid, branch_id, 'try')`；若命中唯一键（已存在 `'try'` 记录，可能是重试或已被补偿占位），直接跳过业务执行，**单步同时解决幂等与防悬挂**；
2. **逆向分支（`Cancel` / `Compensate`）**：同事务内先尝试插入 `(gid, branch_id, 'try')`——若插入成功，说明正向从未提交，**立即拦截空补偿**且该记录永久占位阻断后续迟到正向（防悬挂）；若命中唯一键说明正向已提交，再尝试插入 `(gid, branch_id, 'cancel')`，仅在插入成功时执行补偿，保证补偿严格幂等。

> **核心铁律**：依靠单表唯一键实现物理互斥，**严禁在 `READ COMMITTED` 下跨两张表手搓写偏斜互斥协议**（MySQL 驱动 `RowsAffected` 与活跃事务内锁语义陷阱见 §3）。

### 2.4 各范式高频易错点与必守防线

选定 §2.2 的具体范式后，无论使用成熟引擎还是受限自研，均须针对该范式的高频易错点落实对应防线：

| 已选范式 | 高频易错点（AI 与工程实战坑） | 必守防线与门禁 |
|---|---|---|
| **二阶段消息 / Outbox / CDC** | `dedupe_key` 漏维度或撞键不校载荷哈希静默吞单；租约过期后迟到副本把 `DONE` 覆写回 `PENDING`/`DEAD`；物理删除 `DONE` 行致唯一键失效、旧消息穿透重入；毒丸卡死队列 / 满批丢唤醒停滞 / 新单抢占致老单饿死；`last_error` 按字节截断破坏 UTF-8 致写入报错 | `dedupe_key` 经统一作用域构造器覆盖租户/周期/用户（**G1**：`db/outbox-dedupe-key-scope`），同键校验载荷哈希冲突即报错；`FOR UPDATE SKIP LOCKED` + UUIDv7 `lease_token` + `WHERE status='PROCESSING' AND lease_token=? AND lease_until>NOW` 租约围栏；`DONE` 行**软删除**永久保活唯一键；瞬时重试 vs `Permanent(err)` 熔断 `DEAD` + 死信告警；按 `kind`/批次控速 + TLA+ 验调度活性；`last_error` 按 UTF-8 rune 边界截断 |
| **SAGA（正向 + 逆向补偿）** | 拿不确定失败（超时/`503`）或未落屏障的泛化校验错触发补偿致迟到正向成功引发双花/超发；空补偿与悬挂；盲退（未核验原正向已提交）或补偿不幂等；回执 TTL 清理后历史重放穿透；`READ COMMITTED` 下跨两表手搓互斥写偏斜，或往 `op_receipts` 写空回执充当拒绝（滚动升级旧节点误读成已提交） | 严格按 §2.1 错误三分法，Abort 仅走唯一窄白名单 `CanSafelyAbort(err)`；下游统一走 §2.3 **单表唯一键子事务屏障 `(gid, branch_id, op)`**（禁两表手搓互斥、禁往 `op_receipts` 写空回执；若受限使用独立拒绝表须线性化读围栏 fail-closed）；退费核验原正向已提交且永久账本/终态状态机拦截 TTL 清理后重放（命中重放严禁二次改账）；异常分支挂轻量在途补偿自动收敛（**G1**：`debit-refund-requires-tombstone`） |
| **TCC（Try - Confirm - Cancel）** | 除幂等/空补偿/悬挂外，`Try` 冻结资源未设超时回收导致泄漏；把可失败的业务校验拖到 `Confirm` 阶段导致无法回滚卡死；冻结额与可用余额/对账口径分裂 | 全部业务校验与资源预留收口在 `Try`，确保 `Confirm`/`Cancel` 在业务语义上必成功且幂等；三阶段统一接入单表子事务屏障；冻结资源纳入统一账本/视图口径并配超期对账回收 |
| **XA（数据库层 2PC）** | 高并发核心路径误用致跨网 `PREPARE → COMMIT` 期间行锁长持、连接池雪崩；协调器崩溃遗留悬挂 `PREPARED` 事务长期锁表；旧版 DB 主从切换丢 `PREPARED` 分支 | 严禁用于高并发核心路径（仅限低并发强一致）；配置 `XA RECOVER` 巡检与超时告警，上线前验证目标 DB 版本在 HA 切主下的恢复行为 |
| **Workflow / 检查点续跑（长程与批处理）** | 单事务全量扫表撞 RPC 超时整事务回滚死循环；单条确定性毒丸无限打回卡死整批；Durable Execution 编排层混入非确定性调用（系统时钟/随机数）导致重放分叉；重放命中已提交回执却漏判 `Replayed` 重复触发副作用；自研两阶段状态机撞 `1062` 未回滚或重试耗尽返回中间态 `PREPARED` | 优先采用 Durable Execution 引擎，编排代码保持确定性（外部 IO 封装进 Step/Activity）；自研批处理强制**有界分页 + `has_more` 持久游标** + 确定性毒丸隔离推进（示例见 [`../examples/go-service-arch/`](../examples/go-service-arch/)）；重放严格判 `Replayed` 防双发；状态机撞 `1062` 必回滚，重试耗尽严禁返回 `PREPARED` |

**跨范式统一治理底线**：

- **台账门禁与唯一瘦内核**：弱一致副作用（推送、缓存失效、埋点）必须在本地事务提交后事务外 best-effort 执行（**G1**：`rpc/best-effort-notify`）；所有跨服写编排纳入调用图自动台账门禁（**G1**：`db/distributed-tx-catalog`），**SAGA/TCC** 强制绑定 TLA+；若环境受限无法引入成熟引擎而必须自研，全仓**仅允许一套公共瘦内核**（严禁各业务域各自手写私有 Saga、墓碑表或轮询器）。
- **时间与发布为一等不变量**：`Prune`（回执/屏障 TTL 清理）及滚动升级/回滚期的双版本双向兼容，必须作为协议一等状态纳入设计（绝非上线后运维细节）。
- **三层验证铁律**：公共内核 **TLA+ 正反放毒双验（含脏世界五维，见 [formal-verification.md](formal-verification.md)）** + **真实数据库多连接并发交错集成测试** + 每条跨服写编排的 **6 类标准化对抗故障矩阵单测**（见 [evaluation.md](evaluation.md)）。

---

## 3. 单库并发控制、全局锁序与 `READ COMMITTED` 工程护栏

### 3.1 事务边界与锁区间门禁

| 规矩 | 工程原因 | 推荐门禁层级与检查形态 |
|---|---|---|
| **默认无事务 + 单条原子 SQL 优先** | 全局 `READ COMMITTED` + 禁 ORM 默认事务（如 GORM `SkipDefaultTransaction: true`）；减少 `BEGIN`/`COMMIT` 往返与锁持有 | **G1**：`db/no-implicit-tx` + 事务台账双向校验 |
| **禁纯只读默认读写事务与只读 `FOR SHARE`** | `READ COMMITTED` 下普通事务无跨语句快照收益；确需跨多表一致快照改用无锁 `REPEATABLE READ + ReadOnly` MVCC | **G1**：`db/no-readonly-default-tx` |
| **禁新增跨表 / 跨分片域事务** | 防止单事务触碰不同分片域表阻断未来水平拆库；仅同分片域强一致原子写允许显式准入 | **G1**：`db/no-cross-table-tx`（棘轮基线 + 显式原因豁免） |
| **剥离伪强一致 + 窄锁主行 + 禁事务前冗余预读** | 强一致事务只锁参与不变量守恒的最小集合：非核心派生统计/报表移出金融事务（提交后独立幂等 `UPSERT`）；软容量护栏禁全局单行计数器 `FOR UPDATE` 热点锁（改业务表索引计数）；仅改标量/余额只锁主行不拉子表；拦截事务前冗余预读同一重聚合 | **G1**：`db/no-pretx-duplicate-load`；**G2**：窄锁路径零子表 SQL 预算断言 |
| **写事务尾部禁夹带只读组装** | 写后继续 `First`/`Find`/`load*` 会拉长行锁持有时间；先 `Commit` 释放行锁再在事务外读组装 | **G1**：`db/no-trailing-read-in-tx` |
| **事务闭包内严禁外部 IO** | 在 DB 事务内调 Redis、下游 RPC 或出站 HTTP，一旦下游抖动将迅速打满连接池并引发级联死锁 | **G1**：`db/no-external-io-in-tx`（覆盖闭包及同包可达辅助函数） |
| **读路径零写锁** | 只读查询禁止同步触发写补偿或写事务，防止高并发读刷新争用同一行写锁并引发唯一键冲突 | **G1**：`db/no-write-in-read-op` |

### 3.2 全局锁序（2PL 防死锁）与 `READ COMMITTED` 四条硬规矩

当 §1.3 通过合库/统一账本消灭分布式事务后，高并发写竞争汇聚到单库 **Strict 2PL（两阶段锁）**内；预防 AB-BA 死锁（InnoDB `1213` / PG `40P01`）的根本理论是破坏 Coffman 死锁四条件中的**循环等待（Circular Wait）**——对所有同步加锁资源建立**全局全序（Canonical Lock Order）**（跨库的 XA、同步锁多账户的 TCC `Try` 与 Redis 多键锁缺乏全局等待图检测器，死锁只能硬扛超时雪崩，同样必须按资源 ID 全序申请）。

按架构层次选择对应工具与落位：

- **进程内互斥锁**：直接使用成熟的 `lockdep` 类工具，在测试期动态构图提前捕获潜在死锁环——Linux `lockdep`、Go `go-deadlock`、C++ `absl::Mutex`、Rust `tracing-mutex` / `parking_lot`。
- **数据库引擎层**：传统 2PL 关系库仅事后被动等待图杀事务回滚；超高并发核心账本可选择确定性并发控制引擎（如 **TigerBeetle** / Calvin 架构）或单实体串行排队的 Virtual Object / Actor 运行时，从结构上消灭 2PL 死锁。
- **SQL / ORM 应用层（SQL 版 `lockdep`）**：SQL 行锁粒度绑定业务表与主键，通用 ORM 缺乏现成锁序校验库；推荐在事务上下文内置轻量运行期锁序守卫（**`LockGuard[Rank]`**，纯代码且由生产持久化与内存单测共用），强制**跨表秩单调递增**（如 `RankGate < RankAccount < RankAsset < RankLedger`）与**同表多行按主键字典序升序批量加锁**，将死锁隐患前移到单测期 **0ms 快速失败**。

在此基础上，MySQL `READ COMMITTED` 须配合四条防死锁与驱动陷阱硬规矩：

1. **防 `S→X` 锁升级死锁（含 ORM 变体）**：固定锁序挡不住两事务同持 S 锁后就地升级 X 锁——严禁活跃多语句事务内对共享/热点行无条件 `INSERT IGNORE` 或 ORM 修饰符变体（如 GORM `clause.Insert{Modifier: "IGNORE"}`，**G1**：`db/no-insert-ignore-in-tx`）；缺行初始化改为「`SELECT ... FOR UPDATE` 缺行 → 回滚释放全锁 → 事务外无锁补建 → 重试事务」；全局/周期门禁行普通业务一律 `FOR SHARE`，仅状态切换用 `FOR UPDATE`。
2. **禁写路径遍历无序 `map` 隐式乱序拿锁**：`INSERT`/`UPDATE`/`DELETE` 隐式获取行 X 锁，事务写路径严禁遍历无序 `map` 发 SQL（**G1**：`db/no-unsorted-map-write-in-tx`）。
3. **禁 ORM `OnConflict{DoNothing}` 依赖 `RowsAffected` 判重**：MySQL 驱动常见 `clientFoundRows=true` 配置下，ORM（如 GORM `clause.OnConflict{DoNothing: true}`）生成的 `ON DUPLICATE KEY UPDATE` 命中唯一键冲突时仍返回 `RowsAffected == 1`，据此判重会静默失效（**G1**：`db/no-onconflict-do-nothing-rows-affected`）；改用普通 `Create` + 捕 `1062` 判重或回查主键比较。
4. **回执表先无锁快查再尾部 `INSERT` 兜底**：`READ COMMITTED` 对不存在回执主键做 `SELECT ... FOR UPDATE` 无间隙锁且白增 RTT；先普通 `SELECT` 快查已提交回执，未命中则执行业务并在尾部 `INSERT` 靠 `1062` 兜底；撞 `1062` 回查赢家若因赢家回滚致查无此行，按短暂并发冲突重试而非误报永久幂等冲突，外层统一配 `1213` 指数退避重试。

---

## 4. 查询防放大（N+1）与关系存储范式

### 4.1 彻底消灭循环放大（N+1）与无界查询

| 规矩 | 工程原因 | 推荐门禁层级与检查形态 |
|---|---|---|
| **服务层禁循环单条读与仓储伪分页循环** | 拦截编排层循环逐项 `Get*`/`Load*` 及仓储层非 `WHERE ... IN ?` 分片的 `Find`/`Pluck` 循环；改用 `ScanPages`、批量 `IN (...)`、缓存或请求内记忆化 | **G1**：`db/no-read-in-loop`（棘轮冻结小集合存量，硬拦新增） |
| **禁循环内逐条开写事务 / 逐笔过账** | 遍历内逐条起事务或逐笔调账本 `Commit` 会成倍放大刷盘与行锁竞争，应聚合后单次落库（周期初始化账户/分桶提前预建） | **G1**：`db/no-tx-in-loop`（覆盖循环内账本 `Commit`） |
| **仓储层禁循环逐行写** | 禁止循环逐行 `Exec`/`Create`/`Save`/`Update`；统一块状多行 `INSERT ... ON DUPLICATE KEY UPDATE`（如每批 ≤ 200 行） | **G1**：`db/no-exec-in-loop` |
| **禁循环串行发跨服 RPC** | 单次产出 `1..N` 个下游调用时须提供批量 RPC 或受控并发（带 `ctx` 派生），严禁串行扇出 | **G1**：`rpc/no-call-in-loop` |
| **列表查询必带 `LIMIT` 上界与分页/全量类型分轨** | 防止无上界 `Where(...).Find(...)` 引发慢查询与 OOM；按 Parse, Don't Validate 区分交互式真分页 `Page[T]{Items, HasMore}` 与全量键集扫描 `ScanPages`（每页独立 `Session` 防游标污染，示例见 [`../examples/go-gorm-patterns/`](../examples/go-gorm-patterns/)）——严禁对结算/聚合/清理用单次 `.Limit(N)` 充数造成伪全集静默截断，跨租户/跨实体批量拉取禁共用单一总 `LIMIT` 导致大户饿死后序实体 | **G0**：`Page[T]` vs `ScanPages` 分轨 + **G1**：`db/no-unbounded-find`（棘轮基线） |
| **聚合仓储「写必 diff + 读分全量与窄读」** | 落库前对比读前快照，未变更子表不发 SQL；按写频与所有权提供窄读与局部更新接口，严禁拉整棵子表树或整树覆写 | **G2**：高频链路单测挂 DB callback 统计单请求 SQL 数并设硬预算（如 `<= 15`） |

### 4.2 聚合最小不变式边界、关系存储范式与 Schema 防静默陷阱

- **最小强不变式边界（Aggregate / Lock Unit）与数据代数对齐**：一致性边界只收纳**必须在单事务内维持强不变式**的最小子集（在 Transaction Script + Narrow DAO 落地中直接对应显式 `LockRank` 与窄锁单元；高频热子表、独立演进状态或大集合拆出独立锁阶与独立缓存域，降低锁冲突与读写放大）；写入必须匹配数据代数——**标量字段可覆写，集合/关系/只追加子表只能按增量做单调增删（`INSERT` / 差量 `DELETE`），严禁随主实体做“先全删再重插”整块覆写**（并发读改写下会静默吞掉另一协程刚写入的成员）。
- **禁止自增代理主键与分配型序号**：行身份使用可读复合业务键或应用侧有序唯一键（如 UUIDv7）；禁止 `MAX(seq)+1` 或应用侧计数器发号，序号仅表达聚合/事务内下标。
- **禁止物理外键与两列 KV 文档表**：引用一致性在同库事务内由仓储层显式校验，逻辑归属通过独立 ER 清单文件声明并由 Schema 检查器校验。
- **默认软删除 + 受限作用域，不硬删除**：业务实体、事件流水与通用 `<svc>_outbox` 默认用 `deleted_at DATETIME(6) NULL` 或状态机终态软归档（保留审计链并永久保活唯一键防旧键穿透重入）；软删表的常规读、`COUNT` 与配额校验须经受限作用域（**G0** `ActiveScope`）默认注入 `deleted_at IS NULL`，杜绝手工漏写条件导致已删数据污染统计或占满配额。受控物理清理仅限：短期幂等回执 TTL 批删、已归档历史周期临时表批删、聚合子表差量同步及 DBA 离线分区下线。
- **禁止 `WHERE JSON_EXTRACT / ->>` 全表扫描**（**G1**：`db/no-json-extract-where`），**附属 JSON 列四项准入边界**须同时满足：① 主表已有业务主键与可查询核心列；② 无跨行 `WHERE`/`JOIN`/`SUM`/唯一约束诉求；③ 与主行强事务原子绑定；④ 有界小体量（稳定在几 KB 内），严禁塞入无界增长流水。
- **Schema 完备性与静默陷阱守卫**：
  - **复合键与派生标识列宽下限**：`dedupe_key`、`op_id`、`receipt_key`、`order_id` 等易拼接维度的列须满足最小宽度（`VARCHAR(>= 128)`，索引列推荐 `191`），防运行期不可重试 MySQL `1406`（`ER_DATA_TOO_LONG`）；
  - **横向生命周期清理完备性门禁**：Schema 自动发现含周期+身份列的全部业务表，与声明式清理注册表 1:1 双向对齐（显式声明清理策略与零残留条件，或填写豁免理由），杜绝新增资产表漏改租户注销/周期归档清理；
  - 其余静态护栏：ORM 匿名嵌套缺 `embedded` 标签（`db/gorm-embedded-tag`）、ORM 裸字符串查询列名↔SQL DDL 对拍（防线上 `1054`）、`ascii_bin` 列缺 ASCII 守卫直接 `LIKE` 报错（`db/ascii-col-like-guard`）、物理删除审计/账本/回执表（`db/no-delete-audit-or-receipt`）、定时清理器（Janitor）集中台账门禁。

---

## 5. Redis 集群安全与共享缓存治理

### 5.1 Redis 集群与并发红线

| 规矩 | 工程原因 | 推荐门禁 |
|---|---|---|
| **键空间强制命名空间隔离** | 所有键、Pub/Sub 频道、SCAN 模式经唯一键构造函数注入环境前缀，防多环境串键 | **G1**：`redis/raw-key-prefix`、`redis/key-arg-namespace` |
| **禁无界阻塞命令** | 禁止 `KEYS`/`SMEMBERS`/`HGETALL`/`LRANGE 0 -1`，改用 `SCAN`/`SSCAN`/`HSCAN` 或有界范围防主循环阻塞与 OOM | **G1**：`redis/no-unbounded-cmd`（已知小集合棘轮基线） |
| **写入强制显式 TTL** | 禁止 `Set`/`SetNX` 传 `TTL=0` 防僵尸键吃光内存；永久状态键须显式豁免并登记清理策略 | **G1**：`redis/require-ttl` |
| **在线排他态优先原生命令、默认拦重型 Lua** | 实时路由、租约、分布式锁与席位占坑优先业务代码 + 原生 `SET NX` + 单键 `WATCH`，防难测大段 `cjson` Lua 或单槽 `{hash_tag}` 热点；小范围原子原语经举证放行 | **G1**：`redis/no-lua-script`（默认拦、支持举证豁免） |
| **集群分片与 Lua 安全** | 获准的多键命令/事务/Lua 所有键带共享 `{hash_tag}`；Lua 内所有键来自 `KEYS[]`，禁动态拼键 | **G1**：`redis/multi-key-hash-tag`、`redis/lua-no-dynamic-key` |
| **禁循环 `WATCH` 与持 `WATCH` 外部 IO** | 乐观锁前先快照预过滤，严禁遍历集合逐个 `WATCH`；`WATCH` 回调内严禁 MySQL/RPC/HTTP 外部 IO | **G1**：`redis/no-watch-in-loop`、`redis/no-external-io-in-watch` |
| **Pub/Sub 缓冲下限与禁消费循环同步 IO** | 显式传足够缓冲（如 `WithChannelSize(>= 1024)`）防默认 100 槽静默丢包；消费主循环严禁同步 IO 或无 `default` 阻塞发送防队头阻塞 | **G1**：`redis/pubsub-channel-size`、`redis/no-blocking-io-in-pubsub` |

### 5.2 共享缓存治理原则

1. **按领域实体建缓存，不按单接口建缓存**：避免同一份事实拆出多套孤立缓存、漏删失效。
2. **默认共享缓存，慎用本地 L1**：写前校验或幂等判定默认走共享 Redis 防多副本脏读；确需本地 L1 须评估跨节点失效延迟且禁止用于写前判定。
3. **写提交点主动失效 + 读命中按墙钟重算**：持有缓存的业务包须有显式失效路径（**G1**：`cache/missing-invalidation`）；含到期时间的实体（权限吊销、配额、租约等）读命中后按实时墙钟重算生效态，不靠缓存 TTL 兜底过期。
4. **全仓缓存目录防碰撞 + 空值防穿透**：维护统一缓存目录（如 `docs/storage/cache.md`）校验 `domain` 全局唯一；允许缓存合法空结果防高频穿透。

---

## 6. 无状态横向扩展、安全边界与平滑发布

- **无状态铁律与单机内存态显式权衡**：无状态微服务 `ingress`/`service` 禁止持有进程内锁保护 `map` 或 `sync.Map` 状态容器（**G1**：`scale/no-inproc-stateful-map`）；生产代码使用单机内存限流器、进程内缓存或非内存仓储持有本地锁状态容器（如 `Mutex+map`/`sync.Map`/`singleflight.Group`）时，须显式声明多副本权衡理由（**G1**：`scale/local-state`）；禁止业务服务内起未协调的裸 `Ticker`，周期任务收口到单调度器或分布式租约（**G1**：`scale/no-uncoordinated-ticker`）。
- **防监控与内存打爆**：指标标签严禁高基数标识（`openid`/`uid`/`user_id`/`op_id`/`order_id`/`conn_id`/`session_id`/`trace_id`，**G1**：`obs/no-high-cardinality-label`），高基数信息只进 Trace/日志；读写外部流严禁无界 `io.ReadAll`，须包裹 `LimitReader`/`MaxBytesReader`（**G1**：`sec/no-unbounded-readall`）。
- **微服拓扑与协议防退化**：跨服务依赖边登记白名单 DAG（**G1**：`arch/service-dependency-dag`）；下游 RPC 超时强制落入上下界（**G1**：`rpc/timeout-budget`）且写接口必带幂等键并派生下游 `op_id`；已发布错误码（`code`/`reason`）冻结不可删改（**G1**：`proto/error-code-immutable`）；状态变更优先长连接推送且事件名登记单一枚举 SSOT（**G1**：`proto/ws-notify-event-ssot`）；限制新业务源文件行数上限（如 ≤ 800 行，**G1**：`maintain/file-line-budget`）并禁止绕过静态配置真源手写硬编码映射表（**G1**：`catalog/no-hardcoded-catalog-map`）。
- **生产安全底线与故障域隔离**：
  - 独立只读 `/healthz` `/readyz` 端口并将关键配置/订阅 watcher 活性接入 `/readyz`；停机严格执行 `after-drain`（先摘流排空在途请求，再关后台消费者与存储连接）；运维/Admin 端口（配置查看、`pprof`、动态日志级别等）仅监听 `127.0.0.1` 且不暴露到 K8s `Service`；
  - **按故障域隔离**：集群级探活或指标异常仅摘流 `/readyz`，绝不回写全局总闸拖垮健康分片；
  - **高危资产操作独立 RBAC + 维护门禁覆盖存量会话**：后台高危资产发放/调账权限独立于普通运营操作并设单次数量上界；停服维护门禁同时拦截存量活跃会话并放行 `logout`；
  - **凭证类型隔离与出站重定向收口**：敏感令牌/密钥在类型层封装为不可打印 `Secret`（禁进日志与普通序列化）；携带认证头或内网凭证的出站 HTTP Client 默认禁用自动重定向（或重定向策略显式剥离 `Authorization`/`Cookie` 等敏感头），防 30x 跳转到非信任域泄漏凭证。
- **平滑发布与零空窗 DDL 纪律**：
  - **业务进程启动绝不自动跑 DDL**：结构变更由独立迁移工具/Job 在发布编排层可控执行，执行前校验库内记录版本名与本地迁移文件名一致防合并漂移；
  - **向后兼容先迁、破坏性变更后迁**：加表/加列/加索引在业务新镜像上线**之前**执行；删表/删列在所有旧版本实例下线**之后**执行；
  - **非事务幂等写入降噪**：非活跃多语句事务内的预期并发唯一键写入，优先用原生 `INSERT IGNORE` + `RowsAffected == 0` 回查，避免预期冲突污染 APM 告警（与 §3 区分：活跃事务内热点行禁 `INSERT IGNORE`，且 `clientFoundRows=true` 下禁依赖 ORM `OnConflict{DoNothing}` 的 `RowsAffected`）。

---

## 7. Day 1 快速落地清单

初始化或改造高性能后台项目时，建议按以下顺序分批落地：

1. **先定数据归属与一致性模式（§1–§2）**：强耦合资金、库存与排他资产优先同库或单一复式账本用本地 ACID 消灭分布式事务；确需跨域时按 §2.2 优先选用二阶段消息/Outbox/CDC 与成熟编排/单表子事务屏障，避免从零手搓分布式事务内核。
2. **落 G0 强类型与受限边界**：资金/金额用整数最小单位新类型（禁浮点）、业务时钟与物理墙钟分离、强类型 ID 与受限流、真分页 `Page[T]` 与全量 `ScanPages` 分轨、软删 `ActiveScope`、封闭枚举及不可打印 `Secret`。
3. **启用高 ROI 的 G1 静态门禁**：`db/no-external-io-in-tx`、`db/no-readonly-default-tx`、`db/no-insert-ignore-in-tx`、`db/no-onconflict-do-nothing-rows-affected`、`db/no-unsorted-map-write-in-tx`、`db/no-write-in-read-op`、`db/no-read-in-loop`、`db/no-exec-in-loop`、`db/outbox-dedupe-key-scope`、`redis/no-unbounded-cmd`、`redis/require-ttl`、`redis/no-lua-script`、`redis/pubsub-channel-size`、`redis/no-blocking-io-in-pubsub`、`scale/no-inproc-stateful-map`、`scale/local-state`、`obs/no-high-cardinality-label`、`maintain/file-line-budget`，并尽早建立封装器展开式事务台账、复合键列宽下限、横向生命周期清理注册表与 `db/distributed-tx-catalog`。
4. **补核心路径 G2 预算与三层验证**：为核心读写接口加单请求 SQL 数/Redis RTT 上限断言、窄锁零子表验证与并发 `-race` 测试；对高危写协议与跨服写编排落实三层验证（公共内核 TLA+ 脏世界放毒回归 + 真实数据库多连接并发交错测试 + 6 类标准化对抗故障矩阵单测，见 [formal-verification.md](formal-verification.md) 与 [evaluation.md](evaluation.md)）。
5. **接入 G3 周期进化**：在 [evolution.md](evolution.md) 的 Trace 巡检中固定追踪「单请求 DB Span > 30」的高放大链路，配合每日 `fix-to-gate` 缺口回顾持续把新坑下沉到 G0/G1。
