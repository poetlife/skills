# 架构画像：高性能后台（High-Performance Backend）

本 reference 是可叠加在任意语言栈（Go / Node.js / Python 等）之上的**高性能后台架构画像**，面向高并发微服务、资金/账本、交易、社交或游戏后台项目。初始化或补全项目时，与对应语言规范及 [static-checks.md](static-checks.md) 组合使用。

> **落位顺序**：遵循 [static-checks.md](static-checks.md#2-规矩到门禁的四级成熟度漏斗g0--g3) 的 **G0（类型系统）→ G1（L0 静态门禁）→ G2（L1 运行期预算探针单测）→ G3（运行期 Trace/Evolution 巡检）** 漏斗，优先用低成本、零误报层级锁死规矩。

---

## 1. 数据库事务与锁区间治理

高并发后台的绝大多数雪崩与长尾尖刺来自隐式事务、长锁区间和事务内外部 IO。

| 规矩 | 工程原因 | 推荐门禁层级与检查形态 |
|---|---|---|
| **默认无事务 + 单条原子 SQL 优先** | `READ COMMITTED` + 禁 ORM 默认事务（如 GORM `SkipDefaultTransaction: true`）；单表条件更新用带 `WHERE` 原子 SQL，减少 `BEGIN`/`COMMIT` 往返与锁持有 | **G1**：`db/no-implicit-tx`（默认禁新增事务，仅账本过账、回执绑定、强一致状态机跃迁经显式准入/棘轮基线放行） |
| **禁纯只读默认读写事务与只读 `FOR SHARE`** | `READ COMMITTED` 下只读事务无跨语句快照收益；确需跨多表一致快照改用无锁 `REPEATABLE READ + ReadOnly` MVCC | **G1**：`db/no-readonly-default-tx` |
| **禁新增跨表 / 跨分片域事务** | 防止单事务触碰多张表阻断未来分库分表演进；仅同分片域强一致原子写允许显式准入 | **G1**：`db/no-cross-table-tx`（棘轮基线 + 显式原因豁免） |
| **写事务尾部禁夹带只读组装** | 写操作后继续 `First`/`Find`/`load*` 会拉长行锁持有时间；应先 `Commit` 释放行锁再在事务外读组装 | **G1**：`db/no-trailing-read-in-tx` |
| **事务闭包内严禁外部 IO** | 在 DB 事务内调用 Redis、下游 RPC 或出站 HTTP，一旦下游抖动将迅速打满连接池并引发级联死锁 | **G1**：`db/no-external-io-in-tx`（覆盖闭包及同包可达辅助函数） |
| **读路径零写锁** | 只读查询接口禁止同步触发写补偿或写事务，防止高并发读刷新争用同一行写锁并引发唯一键冲突 | **G1**：`db/no-write-in-read-op` |

---

## 2. 彻底消灭循环放大（N+1）与无界查询

分布式环境下，哪怕单次存储 RTT 仅 1ms，50 次循环放大叠加共享库偶发抖动就会把 P99 拉爆至数百毫秒。

| 规矩 | 工程原因 | 推荐门禁层级与检查形态 |
|---|---|---|
| **服务层禁循环单条读** | 防止编排层在循环（含 `for i := range N` 与经典 `for`）中逐项调 `Get*`/`Load*`；应改用批量 `IN (...)` 查询、缓存或请求内记忆化 | **G1**：`db/no-read-in-loop`（棘轮冻结小集合存量，硬拦新增） |
| **禁循环内逐条开写事务** | 集合遍历内逐条起事务会成倍放大 `Commit` 刷盘与锁开销；应聚合后批量落库 | **G1**：`db/no-tx-in-loop` |
| **仓储层禁循环逐行写** | 禁止在 `for`/`range` 中逐行调 `Exec`/`Create`/`Save`/`Update`；统一块状多行 `INSERT ... ON DUPLICATE KEY UPDATE`（如每批 ≤ 200 行） | **G1**：`db/no-exec-in-loop` |
| **禁循环串行发跨服 RPC** | 单次业务产出 `1..N` 个下游调用时，下游必须提供批量 RPC，或使用受控并发（带 ctx 派生），严禁串行循环扇出 | **G1**：`rpc/no-call-in-loop` |
| **列表查询必带 `LIMIT` 上界** | 无上界 `Where(...).Find(...)` 随业务数据增长会演变为慢查询与内存 OOM | **G1**：`db/no-unbounded-find`（棘轮基线） |
| **聚合仓储「写必 diff + 读分全量与窄读」** | 多子表聚合落库前须对比读前快照，未变更子表不发 SQL；仅读少量标量字段的路径必须提供窄读接口，严禁全量拉取子表树 | **G2**：高频链路单测挂轻量 DB callback 统计单请求 SQL 数并设硬预算（如 `<= 15`） |

---

## 3. 关系存储范式与附属 JSON 准入边界

- **禁止自增代理主键与分配型序号**：行身份使用可读复合业务键或应用侧有序唯一键（如 UUIDv7）；同样禁止 `MAX(seq)+1` 或应用侧计数器发号（实质仍是单写者锁序），序号只表达聚合/事务内下标。
- **禁止物理外键与两列 KV 文档表**：引用一致性由仓储层在同库事务内显式校验，表间逻辑归属通过独立 ER 清单文件声明并由 schema 检查器校验父子列有效性。
- **禁止 `WHERE JSON_EXTRACT / ->>` 全表扫描**：可查询、过滤、排序、唯一约束或对账的字段必须为独立关系列（**G1**：`db/no-json-extract-where`）。
- **附属 JSON 列四项准入边界**（须同时满足）：
  1. **主表完整**：所在表已有显式业务主键与可查询核心关系列；
  2. **无跨行查询/对账诉求**：无需 `WHERE` / `JOIN` / `SUM` / 唯一约束；
  3. **与主行强事务绑定**：随主行状态原子读写；
  4. **有界小体量**：元素数量有明确上限（稳定在几 KB 内），严禁塞入无界增长的流水/历史列表。
- **防静默陷阱**：如 ORM 匿名嵌套缺 `embedded` 标签（`db/gorm-embedded-tag`）、`ascii_bin` 列缺 ASCII 守卫直接 `LIKE` 报错（`db/ascii-col-like-guard`）、物理删除审计/账本/幂等回执表（`db/no-delete-audit-or-receipt`），出现一次即沉淀为 G1 规则。

---

## 4. Redis 集群安全与共享缓存治理

### Redis 集群与并发红线

| 规矩 | 工程原因 | 推荐门禁 |
|---|---|---|
| **键空间强制命名空间隔离** | 所有键、Pub/Sub 频道、SCAN 模式必须经唯一键构造函数注入环境前缀，防多环境串键 | **G1**：`redis/raw-key-prefix`、`redis/key-arg-namespace` |
| **禁无界阻塞命令** | 禁止 `KEYS`、`SMEMBERS`、`HGETALL`、`LRANGE 0 -1`，防大 Key 阻塞单线程主循环或 OOM；改用 `SCAN`/`SSCAN`/`HSCAN` 或有界范围 | **G1**：`redis/no-unbounded-cmd`（已知小集合走棘轮基线） |
| **写入强制显式 TTL** | 禁止 `Set`/`SetNX` 传 `TTL=0`（永不过期），防僵尸键持续吃光内存；永久状态键须显式豁免并登记清理策略 | **G1**：`redis/require-ttl` |
| **集群分片与 Lua 安全** | 多键命令/事务/Lua 所有键必须带共享 `{hash_tag}`；Lua 脚本内所有键必须来自 `KEYS[]`，禁动态拼键 | **G1**：`redis/multi-key-hash-tag`、`redis/lua-no-dynamic-key` |
| **禁循环 `WATCH` 与持 `WATCH` 外部 IO** | 乐观锁前先按快照预过滤，严禁遍历全集合逐个 `WATCH`（O(N) RTT 放大）；`WATCH` 回调内严禁 MySQL/RPC/HTTP 外部 IO | **G1**：`redis/no-watch-in-loop`、`redis/no-external-io-in-watch` |

### 共享缓存治理原则

1. **按领域实体建缓存，不按单接口建缓存**：避免同一份事实拆出多套孤立缓存、漏删失效。
2. **默认共享缓存，慎用本地 L1**：需要用于写前校验或幂等判定的缓存默认走共享 Redis，避免多副本本地 L1 脏读；确需本地 L1 必须显式评估跨节点失效延迟并禁止用于写前判定。
3. **写提交点主动失效 + 读命中按墙钟重算**：持有缓存的业务包必须具备显式失效路径（**G1**：`cache/missing-invalidation`）；含到期时间的实体（封禁、禁言、租约等）读命中后按实时墙钟重算生效态，不靠缓存 TTL 兜底过期。
4. **全仓缓存目录防碰撞 + 空值防穿透**：维护统一缓存目录（如 `docs/storage/cache.md`），由存储检查器校验缓存 `domain` 全局唯一防碰撞；允许缓存合法空结果防高频读穿透。

---

## 5. 无状态横向扩展、安全边界与契约防退化

- **无状态铁律**：无状态微服务 `ingress`/`service` 禁止持有进程内锁保护 `map` 或 `sync.Map` 状态容器（**G1**：`scale/no-inproc-stateful-map`）；禁止在业务服务内起未协调的裸 `Ticker` 后台循环，防多副本扩容后扫描放大，周期任务统一收口到单调度器或分布式租约（**G1**：`scale/no-uncoordinated-ticker`）。
- **防监控与内存打爆**：
  - 指标维度严禁放入高基数标识（`openid`/`uid`/`user_id`/`op_id`/`order_id`/`conn_id`/`session_id`/`trace_id`，**G1**：`obs/no-high-cardinality-label`）；高基数信息只进 Trace Span 或结构化日志。
  - 读取外部响应体或请求体严禁无界 `io.ReadAll`，必须包裹 `LimitReader` / `MaxBytesReader`（**G1**：`sec/no-unbounded-readall`）。
- **微服拓扑与协议防退化**：
  - 跨服务依赖边登记白名单 DAG，拦截未经评审的新增跨服依赖或循环耦合（**G1**：`arch/service-dependency-dag`）。
  - 下游 RPC 客户端超时配置强制落在合理上下界内（**G1**：`rpc/timeout-budget`）；写接口强制带幂等键并派生下游 `op_id`。
  - 已发布错误码（`code` 与 `reason`）用冻结表锁死不可删除或篡改（**G1**：`proto/error-code-immutable`）；状态变更优先经长连接主动推送，事件名登记在单一枚举 SSOT 中（**G1**：`proto/ws-notify-event-ssot`），禁止前端后台轮询读接口。
  - **防 AI 熵增与绕真源**：限制新业务源文件行数上限（如 ≤ 800 行，存量超大文件用棘轮只减不增，`maintain/file-line-budget`）；拦截业务层绕过生成的静态配置/目录真源手写硬编码映射表（`catalog/no-hardcoded-catalog-map`）。

---

## 6. 平滑发布与零空窗 DDL 纪律

- **业务进程启动绝不自动跑 DDL**：表结构变更统一由独立迁移工具/Job 在发布编排层可控执行（生产默认人工/工单确认，开发测试可按需开启 PreSync 幂等迁移）。
- **向后兼容先迁、破坏性变更后迁**：加表/加列/加索引等向后兼容 DDL 在业务新镜像上线**之前**执行；删表/删列必须在所有旧版本实例下线**之后**执行，避免发版窗口爆发缺表/缺列报错。
- **幂等写入降噪**：预期可能并发撞唯一键的幂等注册/写入优先用 `INSERT IGNORE` + `RowsAffected == 0` 回查，避免大量预期内唯一键冲突错误污染 APM Trace 与错误告警。

---

## Day 1 快速落地清单

初始化或改造高性能后台项目时，建议按以下顺序分批落地：

1. **先落 G0 类型**：资金/金额用整数最小单位新类型（禁浮点）、业务时钟与物理墙钟分离类型、ID 与受限流强类型包装。
2. **立即启用高 ROI 的 G1 静态门禁**：`db/no-external-io-in-tx`、`db/no-readonly-default-tx`、`db/no-write-in-read-op`、`db/no-read-in-loop`、`db/no-exec-in-loop`、`redis/no-unbounded-cmd`、`redis/require-ttl`、`scale/no-inproc-stateful-map`、`obs/no-high-cardinality-label`、`maintain/file-line-budget`。
3. **补核心路径 G2 预算单测**：为核心读写接口加单请求 SQL 数/Redis RTT 上限断言与并发 `-race` 测试。
4. **接入 G3 周期进化**：在 [evolution.md](evolution.md) 的 Trace 巡检中固定追踪「单请求 DB Span > 30」的高放大链路，配合每日 `fix-to-gate` 缺口回顾持续把新坑下沉到 G0/G1。
