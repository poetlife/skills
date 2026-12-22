# 架构画像：高性能后台（High-Performance Backend）

本 reference 是可叠加在任意语言栈（Go / Node.js / Python 等）之上的**高性能后台架构画像**，面向高并发微服务、资金/账本、交易、社交或游戏后台项目。初始化或补全项目时，与对应语言规范及 [static-checks.md](static-checks.md) 组合使用。

> **落位顺序**：遵循 [static-checks.md](static-checks.md#2-规矩到门禁的四级成熟度漏斗g0--g3) 的 **G0（类型系统）→ G1（L0 静态门禁）→ G2（L1 运行期预算探针单测）→ G3（运行期 Trace/Evolution 巡检）** 漏斗，优先用低成本、零误报层级锁死规矩。

---

## 1. 数据库事务与锁区间治理

高并发后台的绝大多数雪崩、死锁与长尾尖刺来自过度事务化、隐式事务、伪强一致拉长锁区间以及事务内外部 IO。

### 1.1 先问业务后果，再选写路径（轻路径默认，重路径举证）

是否开事务、是否挂幂等回执，**只由「这次写出错时业务最坏会怎样」决定**，绝不由「封装器顺手」「`Memory` 测试实现想复用同一套读改写逻辑」或「理论上可能 `kill -9`」决定。写路径按三级阶梯选择，**默认停在最低一级**：

| 写路径级别 | 适用业务后果 | 推荐写法 | 典型场景 |
|---|---|---|---|
| **L0 轻路径（默认）** | 重复执行结果相同（覆盖写/单调跃迁）或运维可再改一次 | 单条带前置条件的原子 SQL（`UPDATE ... WHERE <条件>`、`INSERT ... ON DUPLICATE KEY UPDATE`、唯一键撞 `1062` 回查）；**零事务、零回执** | 配置/资料覆写、单调状态推进、低频 GM/运维操作、追加日志/私信 |
| **多步无事务（跨分片/非资金）** | 中途失败留下极低概率残渣，可由唯一键裁决、下次访问或巡检自愈 | 拆成多条单 SQL 按「先占位后生效」顺序推进，并在 spec 写明残渣收敛路径；**严禁为防极端 `kill -9` 强上跨表/跨分片事务** | 登录建号（关联表唯一键裁决 + 输家清孤儿）、配额激活（先条件抢配额再条件激活 + 冲突回补）、改密踢会话 |
| **L1 重路径（显式申请）** | 刷钱/复制资产/双归属、排他资源被双占或严格顺序游标漏号 | 同分片短事务 + 必要门禁锁 + 幂等回执（在线实时排他态优先走原生 Redis，不占 MySQL 事务） | 复式账本过账、资产归属转移、帮库/拍卖冻结、任务租约抢占 |

补充铁律：

- **重路径不得「顺带」**：同一入口仅部分分支涉及硬不变量时，轻分支（如拒绝操作、无附件直写）必须拆为 L0 轻路径，不得因共用分发函数被卷入事务。
- **`Memory` 实现跟随真实存储语义，而不是反过来**：轻路径方法在 `Memory` 中各自实现同等条件判断即可，严禁为了和 `Memory` 共用读改写代码把单条原子 SQL 升格成事务内 `FOR UPDATE`。
- **封装器展开式统一事务台账**：仅拦底层 `.Transaction` 会对 `txRunner`/`opreceipt.Do` 等封装器形成审计盲区；用静态扫描将所有封装器展开到具体业务事务入口，强制与统一事务清单（如 `docs/storage/mysql-tx.md`）双向一致，且每条入口必须写明**去掉事务后的具体事故形态**（只写“原子提交/防并发”不构成理由）。

### 1.2 事务边界、伪强一致剥离与 `READ COMMITTED` 防死锁守卫

| 规矩 | 工程原因 | 推荐门禁层级与检查形态 |
|---|---|---|
| **默认无事务 + 单条原子 SQL 优先** | 全局 `READ COMMITTED` + 禁 ORM 默认事务（如 GORM `SkipDefaultTransaction: true`）；单表条件更新用带 `WHERE` 原子 SQL，减少 `BEGIN`/`COMMIT` 往返与锁持有 | **G1**：`db/no-implicit-tx` + 事务台账双向校验 |
| **禁纯只读默认读写事务与只读 `FOR SHARE`** | `READ COMMITTED` 下普通事务无跨语句快照收益；确需跨多表一致快照改用无锁 `REPEATABLE READ + ReadOnly` MVCC | **G1**：`db/no-readonly-default-tx` |
| **禁新增跨表 / 跨分片域事务** | 防止单事务触碰不同分片域表阻断未来水平拆库；仅同分片域强一致原子写允许显式准入 | **G1**：`db/no-cross-table-tx`（棘轮基线 + 显式原因豁免） |
| **剥离伪强一致 + 窄锁主行 + 禁事务前冗余预读** | 目标不是盲目减表或拍扁 JSON，而是让强一致事务只锁参与不变量守恒的最小集合：非核心派生战绩/报表移出金融事务（提交后独立幂等 `UPSERT`），软容量护栏禁全局单行计数器 `FOR UPDATE` 热点锁（改业务表索引计数）；仅改标量/余额的事务只锁主行不拉子表；拦截事务前冗余预读同一重聚合 | **G1**：`db/no-pretx-duplicate-load`；**G2**：窄锁路径零子表 SQL 预算断言 |
| **写事务尾部禁夹带只读组装** | 写操作后继续 `First`/`Find`/`load*` 会拉长行锁持有时间；应先 `Commit` 释放行锁再在事务外读组装 | **G1**：`db/no-trailing-read-in-tx` |
| **事务闭包内严禁外部 IO** | 在 DB 事务内调用 Redis、下游 RPC 或出站 HTTP，一旦下游抖动将迅速打满连接池并引发级联死锁 | **G1**：`db/no-external-io-in-tx`（覆盖闭包及同包可达辅助函数） |
| **读路径零写锁** | 只读查询接口禁止同步触发写补偿或写事务，防止高并发读刷新争用同一行写锁并引发唯一键冲突 | **G1**：`db/no-write-in-read-op` |

**`READ COMMITTED` 下防 InnoDB `1213` 死锁与并发协议五层守卫**：

1. **禁活跃事务内无条件 `INSERT IGNORE`（含 ORM 变体）**：对已存在热点行执行 `INSERT IGNORE` 或 ORM 修饰符变体（如 GORM `clause.Insert{Modifier: "IGNORE"}`）会在 InnoDB 触发 `S→X` 锁升级死锁（**G1**：`db/no-insert-ignore-in-tx`）；缺行初始化改为「`SELECT ... FOR UPDATE` 缺行 → 返回准备重试错误回滚释放全锁 → 事务外无锁补建缺失行 → 重试事务」。
2. **禁 ORM `OnConflict{DoNothing}` 依赖 `RowsAffected` 判重**：MySQL 驱动常见 `clientFoundRows=true` 配置下，ORM（如 GORM `clause.OnConflict{DoNothing: true}`）底层生成的 `ON DUPLICATE KEY UPDATE` 在命中唯一键冲突时仍返回 `RowsAffected == 1`，据此判重会静默失效（**G1**：`db/no-onconflict-do-nothing-rows-affected`）；应改用普通 `Create` + MySQL `1062` 判重或回查主键比较。
3. **全局固定锁序 + 禁无序 `map` 写库**：同类多行按主键字典序升序加锁，跨表按运行期单调 `lockRank` 守卫（逆序即刻报错）；禁止在事务写路径遍历无序 `map` 发 SQL（**G1**：`db/no-unsorted-map-write-in-tx`）；全局/周期门禁行普通业务一律 `FOR SHARE`，仅状态机切换使用 `FOR UPDATE`。
4. **回执表防无效前置锁与误判**：`READ COMMITTED` 对不存在的回执主键做 `SELECT ... FOR UPDATE` 无间隙锁且白增 RTT；应先普通 `SELECT` 快查已提交回执，未命中则执行业务并在尾部 `INSERT` 靠唯一键 `1062` 兜底；撞 `1062` 回查赢家时若赢家回滚致查无此行，应按短暂并发冲突重试而非误报永久幂等冲突，外层统一配 `1213` 指数退避重试。
5. **高危并发原语收口单一公共库 + TLA+ 放毒验证**：短期业务回执按留存期清理后，由永久账本或业务状态机拦截历史重放（命中重放时严禁再次加减余额投影）；多服务共用的事务会话、`op_id` 生命周期与拒绝墓碑协议（如共享 `pkg/txctx` + Dekker 拒绝屏障统一处理提交/取消竞争）应收口为单一公共原语，配齐 **TLA+ 正反放毒模型** 与 **真实 MySQL 集成测试**，压缩 AI 在各服务重复手写复杂并发协议的自由度。

---

## 2. 跨服务一致性（L0 / L1 / L2）、通用 Outbox 与受限 Saga

多服务独立分库时不做分布式 2PC，按三层一致性边界与自动台账门禁治理：

| 层级 | 范围 | 契约 | 门禁与验证 |
|---|---|---|---|
| **L0. 无事务 / 弱一致** | 纯读、自然幂等覆写、缓存、推送、投影、埋点 | 禁开读写事务；弱一致副作用必须在提交后事务外 best-effort 执行，失败绝不阻断或回滚主业务 | **G1**：`db/no-readonly-default-tx`、`db/no-write-in-read-op`、`rpc/best-effort-notify` |
| **L1. 单域强一致** | 单库本地短事务 | 守住资金守恒、唯一归属与排他状态机；事务内零外部 IO | **G1**：§1 全部事务红线 + 事务台账双向校验 |
| **L2. 跨域安全优先最终一致** | 同时触达本地持久化写与下游写 RPC 的跨域编排 | 任意崩溃/重试/乱序中间态绝不破安全不变量（绝不刷钱/白嫖/双领）；按 **L2-A / L2-B / L2-C** 归类登记 | **G1**：`db/l2-orchestration-catalog`（调用图自动发现跨域写编排，强制登记分型、校验对抗测试存在性，并强制 L2-B 绑定 TLA+ 模型） |

- **L2-A 单向推进（默认首选，免反向退款）**：在本地业务事务内原子入队通用单向 `<svc>_outbox` 表（多 `kind` 复用，不按业务每加一个事件建一张专表），再由后台多副本幂等推完下游：
  - 认领走短事务 `FOR UPDATE SKIP LOCKED` 并签发唯一 UUIDv7 `lease_token`；
  - 所有写回（`MarkDone` / `MarkRetry` / `MarkDead`）用单条条件更新 `WHERE status = 'PROCESSING' AND lease_token = ? AND lease_until > NOW` 做租约围栏，防止迟到旧副本把已完成的 `DONE` 覆写回 `PENDING`/`DEAD`；
  - 区分瞬时故障（指数退避重试）与不可恢复业务拒绝（标记 `Permanent(err)` 立即熔断为 `DEAD`，防毒丸卡死队列）；
  - 下游以确定性 `dedupe_key` 幂等消费，归档清理对 `DONE` 行采用**软删除**以永久保活唯一键防旧键重入；
  - **实战加固五件套**：① 同 `dedupe_key` 入队校验载荷哈希一致，冲突直接报错（防撞键静默吞消息）；② **去重键作用域静态守卫**（**G1**：`db/outbox-dedupe-key-scope`，强制 `DedupeKey` 经统一作用域构造器生成并覆盖 Payload 中的租户/周期/用户维度，防跨周期或跨账号撞键）；③ `last_error` 按 UTF-8 rune 边界安全截断，防截断多字节字符致 MySQL 写入失败；④ 按 `kind`/批次控速防单一重队列饿死其他队列；⑤ 暴露死信计数指标接入告警。
- **L2-B 反向补偿 Saga（受限例外）**：确需“先扣下游 + 失败退回”时，必须配齐四道防线：① 上游触发退费前以原子 `PutIfAbsent` 抢占同一回执键落 `ABORTED` 终态墓碑（撞 `COMMITTED` 绝不退费）；② 异常分支登记轻量在途补偿 Outbox 由巡检自动重试收敛；③ 下游退费核验原扣款已提交（禁盲铸币），且原正向重放前核验永久账本是否已退费；④ 绑定 TLA+ 正反双验模型（**G1**：`debit-refund-requires-tombstone`、`db/l2-orchestration-catalog`）。
- **L2-C 幂等检查点续跑与毒丸隔离**：长程多阶段批量编排（如周期结算、全区封账、批量清退）严禁单事务全量扫表（极易撞 RPC 超时陷入整事务回滚死循环），必须满足：
  - **有界分页 + `has_more` 续跑**：每步按固定页大小推进并持久化检查点游标，单步严格落在 RPC 超时预算内；
  - **单条毒丸隔离**：严格区分确定性不可恢复错误（权限拒绝、参数非法、幂等冲突、目标不存在 → 记录隔离并推进游标）与瞬时故障（重试），防止单条坏数据导致租约回收器无限打回 `PENDING` 卡死整批调度（可编译示例见 [`../examples/go-service-arch/`](../examples/go-service-arch/)）。

---

## 3. 彻底消灭循环放大（N+1）与无界查询

分布式环境下，哪怕单次存储 RTT 仅 1ms，50 次循环放大叠加共享库偶发抖动就会把 P99 拉爆至数百毫秒。

| 规矩 | 工程原因 | 推荐门禁层级与检查形态 |
|---|---|---|
| **服务层禁循环单条读与仓储伪分页循环** | 防止编排层在循环（含 `for i := range N` 与经典 `for`）中逐项调 `Get*`/`Load*`，并拦截仓储层手写非 `WHERE ... IN ?` 分片的 `Find`/`Pluck` 循环绕过无界查询检查；应改用 `ScanPages`、批量 `IN (...)` 查询、缓存或请求内记忆化 | **G1**：`db/no-read-in-loop`（棘轮冻结小集合存量，硬拦新增） |
| **禁循环内逐条开写事务 / 逐笔过账** | 集合遍历内逐条起事务或逐笔调用账本 `Commit` 会成倍放大 `Commit` 刷盘与锁开销；若同时命中多个未建行系统分桶还会触发阶梯回滚重试打爆重试上限——应聚合后单次落库，并在周期开启前预建系统分桶 | **G1**：`db/no-tx-in-loop`（同步覆盖循环内账本 `Commit`） |
| **仓储层禁循环逐行写** | 禁止在 `for`/`range` 中逐行调 `Exec`/`Create`/`Save`/`Update`；统一块状多行 `INSERT ... ON DUPLICATE KEY UPDATE`（如每批 ≤ 200 行） | **G1**：`db/no-exec-in-loop` |
| **禁循环串行发跨服 RPC** | 单次业务产出 `1..N` 个下游调用时，下游必须提供批量 RPC，或使用受控并发（带 ctx 派生），严禁串行循环扇出 | **G1**：`rpc/no-call-in-loop` |
| **列表查询必带 `LIMIT` 上界与通用键集翻页** | 无上界 `Where(...).Find(...)` 随业务数据增长会演变为慢查询与内存 OOM；全仓键集翻页收口到通用 `ScanPages`（每页独立 `Session` 防上一页游标 `WHERE` 污染下一页，示例见 [`../examples/go-gorm-patterns/`](../examples/go-gorm-patterns/)） | **G1**：`db/no-unbounded-find`（棘轮基线） |
| **聚合仓储「写必 diff + 读分全量与窄读」** | 多子表聚合落库前须对比读前快照，未变更子表不发 SQL；仅读少量标量字段的路径必须提供窄读接口，严禁全量拉取子表树 | **G2**：高频链路单测挂轻量 DB callback 统计单请求 SQL 数并设硬预算（如 `<= 15`） |

---

## 4. 关系存储范式、默认软删除与附属 JSON 准入边界

- **禁止自增代理主键与分配型序号**：行身份使用可读复合业务键或应用侧有序唯一键（如 UUIDv7）；同样禁止 `MAX(seq)+1` 或应用侧计数器发号（实质仍是单写者锁序），序号只表达聚合/事务内下标。
- **禁止物理外键与两列 KV 文档表**：引用一致性由仓储层在同库事务内显式校验，表间逻辑归属通过独立 ER 清单文件声明并由 schema 检查器校验父子列有效性。
- **默认软删除，不硬删除**：业务实体、事件流水与通用发件箱（`<svc>_outbox`）默认通过 `deleted_at DATETIME(6) NULL` 或状态机终态做软归档，禁止应用层物理 `DELETE`（既保留审计链，又永久保活业务唯一键防旧键穿透重入）。仅受控例外允许物理清理：短期幂等回执 TTL 批删、已封盘旧周期临时表按留存期批删、聚合子表差量集合同步，以及 DBA 离线冷归档后的分区下线。
- **禁止 `WHERE JSON_EXTRACT / ->>` 全表扫描**：可查询、过滤、排序、唯一约束或对账的字段必须为独立关系列（**G1**：`db/no-json-extract-where`）。
- **附属 JSON 列四项准入边界**（须同时满足）：
  1. **主表完整**：所在表已有显式业务主键与可查询核心关系列；
  2. **无跨行查询/对账诉求**：无需 `WHERE` / `JOIN` / `SUM` / 唯一约束；
  3. **与主行强事务绑定**：随主行状态原子读写；
  4. **有界小体量**：元素数量有明确上限（稳定在几 KB 内），严禁塞入无界增长的流水/历史列表。
- **防静默陷阱与 Schema 完备性守卫**：
  - **复合业务键与派生标识列宽下限**：`dedupe_key`、`op_id`、`receipt_key`、`order_id` 等易拼接租户/周期/用户/`:step` 的列须满足最小宽度（如 `VARCHAR(>= 128)`，索引列推荐 `191`），防止运行期触发不可重试的 MySQL `1406`（`ER_DATA_TOO_LONG`），由 Schema 门禁 + 存量棘轮白名单强制；
  - **横向生命周期清理完备性门禁**：Schema 自动发现含周期+用户身份列的全部业务表，强制与声明式清理注册表 1:1 双向对齐（每张表须显式二选一：声明清理策略与零残留校验条件，或填写豁免理由），杜绝新增资产表漏改清档/弃州清理；
  - 其余静默陷阱——ORM 匿名嵌套缺 `embedded` 标签（`db/gorm-embedded-tag`）、ORM 裸字符串查询（`.Updates(map)/.Select/.Where/.Pluck/.Order`）列名↔SQL DDL 对拍（防删列逃逸编译线上报 `1054`）、`ascii_bin` 列缺 ASCII 守卫直接 `LIKE` 报错（`db/ascii-col-like-guard`）、物理删除审计/账本/幂等回执表（`db/no-delete-audit-or-receipt`）、定时清理器（Janitor）集中台账门禁——出现一次即沉淀为 G1 规则。

---

## 5. Redis 集群安全与共享缓存治理

### Redis 集群与并发红线

| 规矩 | 工程原因 | 推荐门禁 |
|---|---|---|
| **键空间强制命名空间隔离** | 所有键、Pub/Sub 频道、SCAN 模式必须经唯一键构造函数注入环境前缀，防多环境串键 | **G1**：`redis/raw-key-prefix`、`redis/key-arg-namespace` |
| **禁无界阻塞命令** | 禁止 `KEYS`、`SMEMBERS`、`HGETALL`、`LRANGE 0 -1`，防大 Key 阻塞单线程主循环或 OOM；改用 `SCAN`/`SSCAN`/`HSCAN` 或有界范围 | **G1**：`redis/no-unbounded-cmd`（已知小集合走棘轮基线） |
| **写入强制显式 TTL** | 禁止 `Set`/`SetNX` 传 `TTL=0`（永不过期），防僵尸键持续吃光内存；永久状态键须显式豁免并登记清理策略 | **G1**：`redis/require-ttl` |
| **在线排他态优先原生命令、默认拦截重型 Lua** | 在线实时路由/席位/交接单优先用 Go 业务逻辑 + 原生 `SET NX` + 单键 `WATCH`，防止把 `cjson` 状态机塞进难测大段 Lua 或因多键强绑单槽 `{hash_tag}` 造成集群热点；确需单键/小范围原子原语经显式举证放行 | **G1**：`redis/no-lua-script`（默认拦、支持举证豁免） |
| **集群分片与 Lua 安全** | 获准的多键命令/事务/Lua 所有键必须带共享 `{hash_tag}`；Lua 脚本内所有键必须来自 `KEYS[]`，禁动态拼键 | **G1**：`redis/multi-key-hash-tag`、`redis/lua-no-dynamic-key` |
| **禁循环 `WATCH` 与持 `WATCH` 外部 IO** | 乐观锁前先按快照预过滤，严禁遍历全集合逐个 `WATCH`（O(N) RTT 放大）；`WATCH` 回调内严禁 MySQL/RPC/HTTP 外部 IO | **G1**：`redis/no-watch-in-loop`、`redis/no-external-io-in-watch` |
| **Pub/Sub 通道尺寸下限与禁消费循环同步 IO** | 默认 100 槽通道满载会静默丢包，须显式传入足够缓冲（如 `WithChannelSize(>= 1024)`）；消费主循环（含同包可达辅助函数）严禁同步执行 DB/Redis/RPC/HTTP IO 或无 `default` 分支的阻塞 channel 发送，防队头阻塞与反压丢包 | **G1**：`redis/pubsub-channel-size`、`redis/no-blocking-io-in-pubsub` |

### 共享缓存治理原则

1. **按领域实体建缓存，不按单接口建缓存**：避免同一份事实拆出多套孤立缓存、漏删失效。
2. **默认共享缓存，慎用本地 L1**：需要用于写前校验或幂等判定的缓存默认走共享 Redis，避免多副本本地 L1 脏读；确需本地 L1 必须显式评估跨节点失效延迟并禁止用于写前判定。
3. **写提交点主动失效 + 读命中按墙钟重算**：持有缓存的业务包必须具备显式失效路径（**G1**：`cache/missing-invalidation`）；含到期时间的实体（封禁、禁言、租约等）读命中后按实时墙钟重算生效态，不靠缓存 TTL 兜底过期。
4. **全仓缓存目录防碰撞 + 空值防穿透**：维护统一缓存目录（如 `docs/storage/cache.md`），由存储检查器校验缓存 `domain` 全局唯一防碰撞；允许缓存合法空结果防高频读穿透。

---

## 6. 无状态横向扩展、安全边界与契约防退化

- **无状态铁律与单机内存态显式权衡**：无状态微服务 `ingress`/`service` 禁止持有进程内锁保护 `map` 或 `sync.Map` 状态容器（**G1**：`scale/no-inproc-stateful-map`）；**生产代码调用单机内存限流（`ratelimit.NewMemory`）、进程内缓存（`cache.NewMemoryStore`）或非内存 `repo` 持有本地 `Mutex+map`/`sync.Map`/`singleflight.Group` 时，必须显式声明多副本权衡理由**（**G1**：`scale/local-state`），防多副本配额放大或状态漂移；禁止在业务服务内起未协调的裸 `Ticker` 后台循环，周期任务统一收口到单调度器或分布式租约（**G1**：`scale/no-uncoordinated-ticker`）。
- **防监控与内存打爆**：
  - 指标维度严禁放入高基数标识（`openid`/`uid`/`user_id`/`op_id`/`order_id`/`conn_id`/`session_id`/`trace_id`，**G1**：`obs/no-high-cardinality-label`）；高基数信息只进 Trace Span 或结构化日志。
  - 读取外部响应体或请求体严禁无界 `io.ReadAll`，必须包裹 `LimitReader` / `MaxBytesReader`（**G1**：`sec/no-unbounded-readall`）。
- **微服拓扑与协议防退化**：
  - 跨服务依赖边登记白名单 DAG，拦截未经评审的新增跨服依赖或循环耦合（**G1**：`arch/service-dependency-dag`）。
  - 下游 RPC 客户端超时配置强制落在合理上下界内（**G1**：`rpc/timeout-budget`）；写接口强制带幂等键并派生下游 `op_id`。
  - 已发布错误码（`code` 与 `reason`）用冻结表锁死不可删除或篡改（**G1**：`proto/error-code-immutable`）；状态变更优先经长连接主动推送，事件名登记在单一枚举 SSOT 中（**G1**：`proto/ws-notify-event-ssot`），禁止前端后台轮询读接口。
  - **防 AI 熵增与绕真源**：限制新业务源文件行数上限（如 ≤ 800 行，存量超大文件用棘轮只减不增，`maintain/file-line-budget`）；拦截业务层绕过生成的静态配置/目录真源手写硬编码映射表（`catalog/no-hardcoded-catalog-map`）。

---

## 7. 生产安全底线、平滑发布与零空窗 DDL 纪律

- **生产安全与故障域隔离底线**：
  - **只读探针、watcher 活性与 `after-drain` 优雅停机**：独立只读 `/healthz` `/readyz` 端口供 K8s 探活，并将关键本地配置/订阅 watcher 的活性检查接入 `/readyz`；停机钩子严格遵循 `after-drain` 顺序（先摘流排空在途请求，再关闭后台消费者与存储连接）；框架自带 Admin 端口（含 `/cmds/config`、`pprof`、动态改日志级别）仅监听 `127.0.0.1` 且不暴露到 K8s `Service`，防集群内读取明文密钥；
  - **按故障域隔离，严禁全局探活污染局部降级**：全集群 `Ready()` 或指标探活失败仅摘流 `/readyz`，绝不可回写全局总闸把健康分片/故障域一并拖垮；
  - **高危发奖 RBAC 独立 + 维护门禁覆盖存量会话**：后台发奖/铸币权限必须独立于普通运营发信权限并设单次数量上界；停服维护门禁必须同时拦截已登录的存量会话并放行 `logout`。
- **平滑发布与零空窗 DDL 纪律**：
  - **业务进程启动绝不自动跑 DDL**：表结构变更统一由独立迁移工具/Job 在发布编排层可控执行（生产默认人工/工单确认，开发测试可按需开启 PreSync 幂等迁移）；迁移器执行前强制校验库内已记录版本名与本地迁移文件名一致，拒绝合并冲突或重编号导致的静默漂移。
  - **向后兼容先迁、破坏性变更后迁**：加表/加列/加索引等向后兼容 DDL 在业务新镜像上线**之前**执行；删表/删列必须在所有旧版本实例下线**之后**执行，避免发版窗口爆发缺表/缺列报错。
  - **幂等写入降噪**：非活跃事务的预期并发撞唯一键注册/写入优先用原生 `INSERT IGNORE` + `RowsAffected == 0` 回查，避免预期内唯一键冲突污染 APM Trace 与错误告警（注意与 §1.2 区分：活跃多语句事务内禁 `INSERT IGNORE`，且 MySQL `clientFoundRows=true` 下禁依赖 ORM `OnConflict{DoNothing}` 的 `RowsAffected`）。

---

## Day 1 快速落地清单

初始化或改造高性能后台项目时，建议按以下顺序分批落地：

1. **先落 G0 类型**：资金/金额用整数最小单位新类型（禁浮点）、业务时钟与物理墙钟分离类型、ID 与受限流强类型包装。
2. **立即启用高 ROI 的 G1 静态门禁**：`db/no-external-io-in-tx`、`db/no-readonly-default-tx`、`db/no-insert-ignore-in-tx`、`db/no-onconflict-do-nothing-rows-affected`、`db/no-unsorted-map-write-in-tx`、`db/no-write-in-read-op`、`db/no-read-in-loop`、`db/no-exec-in-loop`、`db/outbox-dedupe-key-scope`、`redis/no-unbounded-cmd`、`redis/require-ttl`、`redis/no-lua-script`、`redis/pubsub-channel-size`、`redis/no-blocking-io-in-pubsub`、`scale/no-inproc-stateful-map`、`scale/local-state`、`obs/no-high-cardinality-label`、`maintain/file-line-budget`，并尽早建立封装器展开式事务台账、复合键列宽下限、生命周期清理完备性校验与 `db/l2-orchestration-catalog`。
3. **补核心路径 G2 预算单测**：为核心读写接口加单请求 SQL 数/Redis RTT 上限断言、窄锁零子表 SQL 验证与并发 `-race` 测试，关键 L2-B/Outbox/事务边界叠加 TLA+ 放毒回归。
4. **接入 G3 周期进化**：在 [evolution.md](evolution.md) 的 Trace 巡检中固定追踪「单请求 DB Span > 30」的高放大链路，配合每日 `fix-to-gate` 缺口回顾持续把新坑下沉到 G0/G1。
