# Go 项目规范

本 reference 定义 Go 项目的代码规范、静态门禁（L0）、测试与统一检查入口。适用于单模块项目与多模块大仓（`go.work`）。

## 模块与目录约定

- **单模块项目**：根目录放 `go.mod`，私有业务放 `internal/`，对外包放 `pkg/`，可执行入口放 `cmd/<app>/`。
- **多模块大仓（`go.work`）**：根目录只放 `go.work`，业务服务位于 `services/<svc>/` 且各自拥有独立 `go.mod` 与私有 `internal/`；跨服务公共契约放 `api/`、公共库放 `pkg/`、数据模型/迁移放 `db/`、自研检查与研发工具放 `tools/`。
- **微服务标准四层模型（Pragmatic Hexagonal + Modular Monolith，单向无环）**：`services/* → pkg → api`、`services/* → db`；服务内 `internal/` 仅允许 `ingress → service → repo → entity` 四个一级目录（不平级新开 `domain`/`usecase` 等平行中间层）。业务庞大时按 **Strategic DDD** 显式区分逻辑边界：同一进程允许承载多个平级 **Bounded Context（BC）**，每个 BC 内按业务主题划 **Module 子包** `internal/service/<module>/`，跨模块共用的无状态/低层代码收口至**共享原语子包** `internal/service/shared/<pkg>/`（**技术原语而非 DDD Shared Kernel**）——同 BC 内业务模块保持单向无环（优先零互相 import），`shared/**` 严禁反向依赖业务模块，**同进程跨 BC 严禁互访对方 `repo/*`、严禁共用本地事务、严禁新增共享表**；已建档服务通过 `docs/domain/<svc>.md` + `arch/domain-boundaries` 校验 BC/模块 DAG、数据表 MECE 独占与程序化架构视图零漂移：
  - `entity`：**Functional Core**——纯领域数据结构、静态策划目录与无 I/O 纯函数计算（数值/权限/状态转移），禁依赖传输层（pb/HTTP/RPC）与存储驱动；
  - `service`：**Imperative Shell / Transaction Script**——用例事务编排与内网 RPC/WS 实现，仅依赖 `repo/*/api.go` 纯出站端口（禁直连存储驱动、禁直调具体 `repo.New*`，具体实现由 `cmd/server/` 装配注入）；包内文件按领域概念保持约 150–500 行，**不为躲 800 行红线制造 `<80 行` 碎片文件**；下游 RPC/时钟/埋点出站端口统一收口在 `internal/repo/` 供子包直接复用，**禁止在子包内重复手抄镜像接口、薄转发壳、反向回调或 `aliases.go` 兼容壳**；
  - `ingress`：**Inbound Adapter**——公网 HTTP 接入、鉴权与协议翻译，仅可依赖 `service` 及只读鉴权/配置类 `repo`，禁绕过 `service` 直调业务/写仓储；
  - `repo`：**Outbound Ports (`api.go`) & Adapters (`persist`/`memory`/`peers`)**——底层存储、Narrow DAO、固定锁序、死锁重试、回执落盘与缓存失效收口，禁反向依赖 `service`/`ingress`。
  - **收紧必选依赖与 DI 构造契约**：编译期 DI（如 Wire）在 `cmd/server/` 一次全量装配，顶层门面可匿名嵌入领域子服务（领域子包仅导出 RPC/HTTP 入口与必要装配钩子，包内辅助一律私有防静默遮蔽）；**同步清除 Pre-Wire 遗留的满屏 `if s.dep == nil` / `requireStore()` 等必选依赖判空样板**（仅对明确可选的扩展能力保留判空），且构造器 `New(...)` 发现必选依赖缺失时**返回 wiring `error` 交由 DI 传播，禁止直接 `panic`**。
- **`service ↔ repo` 事务协同与三类反模式**：业务规则 100% 留在 `service`/`entity`，锁序/死锁重试/回执/diff 落盘 100% 留在 `repo`：
  1. 禁向 `service` 暴露可任意发 SQL 或按任意顺序加锁的泄露式 `func(...Tx)` 事务闭包（`arch/no-repo-tx-callback` / `arch/no-service-tx-callback`）；
  2. 禁为绕开 `Tx` 闭包而造塞满业务回调的大结构体 + 巨型 `switch` 分发器把同一条玩法撕裂在两层之间——默认按子域提供扁平强类型具象方法（轻路径为单条原子 SQL）；仅对确需跨表强一致的末位重路径，推荐采用 **`WithinTx(txCtx)` 轻量事务会话 + 窄关系型 DAO**（不引入 `storeTx` 一级缓存或延迟 `flush()`，通过私有 context key 透传会话与单调锁序守卫；窄 DAO 只操作目标列/表，禁止为改单字段加载整棵聚合子表树；并用 ORM `Before` Callback + 入口检查对嵌套事务、混传外层 `ctx` 逃逸出事务及 `txCtx` 传入未适配方法实现 **0ms 快速失败**）；
  3. 禁保留泛化 `Store.update` 事务壳诱发单表轻写顺带升级为重事务。
- **大型仓储与持久化组件物理分层（纯契约父包 + 实现子包）**：小仓储可在同目录放 `api.go` / `mysql.go` / `memory.go`；大型多文件仓储与通用持久化组件（如 `repo/<domain>/`、`pkg/outbox/`）应物理拆分为三层——父包只放零驱动依赖的纯接口/DTO/纯 Go 引擎，`persist/`（或纯 SQL 组件 `mysql/`）子包闭环持久化实现（`*gorm.DB`/`gorm.ConnPool` 永不出实现子包且静态禁止 `service` 导入），`memory/` 子包闭环测试实现（跟随真实存储语义，不与持久化层强绑内部 `tx` 抽象；全局锁序等纯 Go 不变量守卫应抽至共享子包如 `lockorder/` 由 `persist/` 与 `memory/` 共用，避免内存单测漏过锁序违例）。同库协作仓储（如业务仓储与账本/发件箱）在 `cmd/server/` 装配期直接注入，绝不经 `api.go` 或 `service` 透传连接句柄。
- **包入口文件约定（类 Rust `mod.rs` 导航面）**：多文件 Go 包应固定一个一眼可读的入口文件，让人和 AI 打开目录只需先读这一个文件即可掌握包职责、必选依赖与对外契约，避免结构体/构造器散落各处或把大段实现堆进入口文件（单文件可看完的小包如 `<150` 行不强拆；入口包注释只写职责与不变量，**不手抄易过期的本包文件名列表**）：
  - `internal/service/` 及 `internal/service/<subdomain>/` → **`service.go`**：放包注释、核心 `Service` 结构体、必选依赖构造器 `New(...)` 与对外入口声明；多文件包的具体业务流程拆入同包领域文件（如 `transfer.go`、`step.go`、`metrics.go`）；
  - `internal/repo/<domain>/` → **`api.go`**：放包注释（存储边界与不变量）、零驱动依赖的纯接口契约、DTO 与哨兵错误；
  - `internal/repo/<domain>/{persist,memory}/` → **`impl.go`**：放实现结构体 `Store`、构造器 `New(...)` 与编译期接口断言 `var _ domain.Store = (*Store)(nil)`。

> 可编译参考工程：四层骨架/子包/续跑/维护门禁见 [`../examples/go-service-arch/`](../examples/go-service-arch/)；真实 GORM `WithinTx` 防逃逸与泛型键集翻页 `ScanPages` 见 [`../examples/go-gorm-patterns/`](../examples/go-gorm-patterns/)；单一入口 AST 检查器骨架见 [`../examples/go-projcheck/`](../examples/go-projcheck/)。

## 静态检查配置（`golangci-lint` v2）

推荐启用基础静态分析 + 错误链检查（`errorlint`）+ 导出符号 godoc 检查 + `depguard` 分层守门 + `forbidigo` 调用黑名单 + `nolintlint` 豁免治理 + `gofumpt` 格式化。

**`.golangci.yml`**：

```yaml
version: "2"

linters:
  default: none
  enable:
    - govet
    - errcheck
    - errorlint
    - staticcheck
    - ineffassign
    - unused
    - revive
    - depguard
    - forbidigo
    - nolintlint
  settings:
    revive:
      rules:
        # 所有导出符号（type/func/method/const/var/interface 方法）必须有 godoc 且以符号名开头
        - name: exported
          arguments:
            - checkPublicInterface
            - disableStutteringCheck
    forbidigo:
      analyze-types: true
      forbid:
        # 示例：可观测性与 SSOT 唯一入口黑名单（按项目裁剪）
        - pattern: '^context\.(Background|TODO)$'
          msg: '禁止新造根 ctx：请从入口透传 ctx，脱离取消用 context.WithoutCancel(ctx)'
        - pattern: '^http\.NewRequest$'
          pkg: '^net/http$'
          msg: '禁止无 ctx 构造 HTTP 请求：请改用 http.NewRequestWithContext(ctx, ...)'
    nolintlint:
      require-explanation: true
      require-specific: true
      allow-unused: false
    depguard:
      rules:
        # 示例：领域层纯净度守门（按项目实际模块路径调整）
        entity-pure-domain:
          files:
            - "**/internal/entity/**"
          deny:
            - pkg: gorm.io/gorm
              desc: "分层规范：entity 层不得依赖 ORM"
        # 可继续追加：跨服务域模型隔离、禁止绕开统一错误包/密码包等规则
  exclusions:
    generated: lax
    # 注意：不要开启默认 comments preset，否则会吞掉导出方法 godoc 命名格式检查
    presets: []

formatters:
  enable:
    - gofumpt
  settings:
    gofumpt:
      module-path: <your-module-prefix>
  exclusions:
    generated: lax
```

> 若项目已存在 `.golangci.yml`，**不要覆盖**，将缺失的 linter、`depguard`/`forbidigo` 规则与 `gofumpt` 配置增量合并进去。
> 建议配一条离线反向探针测试（在临时目录构造最小 stub 模块故意触发 `depguard`/`forbidigo`/`errorlint`，断言 `golangci-lint` 返回非零且命中目标规则），避免 glob 或 exclusions 写错导致静默失效（详见 [static-checks.md](static-checks.md)）。

## 领域红线统一检查器（AST / Schema）

先尽量用 `golangci-lint` 内置（`depguard` / `forbidigo` / `errorlint`）覆盖单文件调用与 import 黑名单；内置无法表达的单包语法（如裸 `go` 关键字、同包数据流溯源）或跨模块/非 Go 工件（`.proto` / SQL DDL / YAML）规则，统一收敛到仓库内**单一入口**的 `tools/<proj>check`（不要每加一条红线就复制一个独立的 `tools/*check` 二进制）：

- 共用文件遍历、AST 缓存、有因豁免（`//<proj>check:allow <rule-id> <非空原因>`，空原因、重复 ID、未使用豁免均报错）；
- 存量项目使用棘轮基线（新增失败、存量减少时强制收缩）；
- 开启空扫描保护（全仓模式匹配 0 文件直接报 `exit 2`）并禁止符号解析失败时静默跳过；
- 配套元测试与 `-docs-check`（校验规则目录文档不漂移），在 `Makefile` 的 `lint` 目标中于 `golangci-lint` 之前执行。

详细设计标准见 [static-checks.md](static-checks.md)。

## 常用高价值 L0 检查模式清单

落地 Go 后端/微服务项目时，可按以下清单逐项裁剪，优先配进 `.golangci.yml`，内置表达不了的再进 `tools/<proj>check`：

| 类别 | 推荐载体 | 典型检查项 | 防什么问题 |
|---|---|---|---|
| **上下文与可观测性** | `forbidigo` | 禁 `context.Background/TODO`、禁 `http.NewRequest`、业务路径禁无 ctx 的 `log.*f` | 切断 trace、丢失 `trace_id` |
| **出站 HTTP 与配置** | `forbidigo` | 禁 `http.DefaultClient` / `http.Get/Post/...`、禁业务层散落 `os.Getenv/LookupEnv` | 绕过连接池/Filter/配置中心 |
| **错误链与上下文包装** | `errorlint` + `tools/<proj>check` | 禁 `fmt.Errorf("%v", err)`、禁 `err == ErrXxx` 与裸类型断言；棘轮拦截裸返回 `ErrInvalidArgument` 或无上下文 `return err`（`obs/no-bare-invalid-argument` / `obs/no-bare-err-passthrough`） | 丢 `%w` 致业务拒绝误判为 500、线上报错无字段/操作上下文 |
| **分层与 SSOT 入口** | `depguard` + `forbidigo` | `entity` 禁依赖 ORM/pb/RPC 框架、跨服务模型隔离、禁绕开统一启动器/错误包/密码哈希包 | 分层腐化、绕开公共安全与拦截链 |
| **受控并发与裸构造** | `tools/<proj>check`（AST） | 禁裸 `go`（强制带 recover/trace 封装）、经豁免的常驻裸 `go` 强制顶层 `defer recover()`（`ctx/bare-go-must-recover`）、禁 `&http.Client{}` / `new(http.Client)` 零值构造 | 协程 panic 崩进程、绕开出站监控 |
| **同包数据流溯源** | `tools/<proj>check`（AST） | 跨服 `New*ClientProxy` 必挂统一 `ClientOptions()`；Redis 键/频道参数必溯源到命名空间构造函数 | 漏出站 Filter、多环境 Redis 串键 |
| **跨模块架构与死代码** | `tools/<proj>check` | `internal/` 四层目录白名单与单向依赖、**声明式 BC / 模块活地图、同进程跨 BC 隔离与表归属 MECE（`arch/domain-boundaries`）**、禁 `service` 直构具体 `repo.New*`、禁 `ingress` 越层调写 `repo`、禁泄露式 `Tx` 回调、跨服务 RPC 依赖 DAG 白名单、非 `repo` 禁直连存储驱动、全仓死导出与**生产可达性内部死成员清理**（`dead/unused-internal-iface-method`、`dead/unread-service-field`、`dead/unused-internal-service-method` 排除测试孤立调用）、单文件行数棘轮（新文件 ≤ 800 行） | 平行中间层蔓延、横向 BC/模块与表耦合腐蚀、事务闭包泄露、重构后测试“养活”僵尸方法与薄壳、AI 造巨石文件 |
| **DB 事务与防放大** | `tools/<proj>check` / `storagecheck` | 禁只读默认事务/FOR SHARE、默认禁隐式/跨表事务 + 封装器展开式事务台账、禁事务内 `INSERT IGNORE`（含 GORM `clause.Insert{Modifier: "IGNORE"}`）与无序 `map` 写、禁 `OnConflict{DoNothing}` 读 `RowsAffected`（MySQL `clientFoundRows` 陷阱）、禁写事务尾部只读与事务前冗余预读、**禁事务闭包内外部 IO**、禁读路径写锁、禁循环内读写（含 `repo` 手写 `Find/Pluck` 伪分页循环）/开事务/账本 `Commit`/发 RPC、禁无 `LIMIT` `Find`、禁 `WHERE JSON_EXTRACT`、**Outbox 去重键维度守卫**（`db/outbox-dedupe-key-scope`）、**GORM 裸字符串查询列名↔SQL DDL 对拍**、定时清理器与**生命周期清理完备性台账**、跨服写编排调用图台账 | 连接池打满、`1213` 死锁与行锁长尾雪崩、N+1 放大、跨周期撞键、删列逃逸线上 `1054`、新表漏接清理、跨服一致性失控 |
| **Redis 与缓存安全** | `tools/<proj>check` / `storagecheck` | 禁 `KEYS`/`SMEMBERS`/`HGETALL`/`LRANGE 0 -1`、写必显式 TTL、默认拦截新增重型 Lua 脚本（`redis/no-lua-script`）、多键/Lua 共享 `{hash_tag}` 与 `KEYS[]`、禁循环 `WATCH` 与持 `WATCH` 外部 IO、**Pub/Sub 通道尺寸下限与禁消费循环同步 IO**（`redis/pubsub-channel-size`、`redis/no-blocking-io-in-pubsub`）、缓存包必有失效路径且 `domain` 全局防重 | 大 Key 阻塞、僵尸 Key OOM、重型 Lua 单槽热点、Pub/Sub 丢包与队头阻塞、缓存碰撞与写脏读 |
| **无状态扩展与安全** | `tools/<proj>check` | 无状态服务禁 `Mutex+map`/`sync.Map` 与裸 `Ticker`、**单机内存限流/缓存与 `repo` 本地状态显式权衡**（`scale/local-state`）、监控维度禁高基数键（`openid`/`op_id`/`order_id` 等）、禁无界 `io.ReadAll`、已发布错误码冻结不可变、推送事件名与冒烟 HTTP 路由 SSOT 校验 | 多副本配额/状态漂移、时序库基数爆炸、大响应体 OOM、客户端与测试契约漂移 |
| **跨工件契约一致性** | `tools/<proj>check` | proto 声明的 RPC 必有注册与实现（解析失败禁静默跳过）；配置 YAML 下游 callee 与超时预算上下界校验；热更配置字段必有运行期热读路径；禁绕过 `*.gen.json` 手写映射；枚举语义字段禁裸字符串字面量 | 调用落空、配置拼写漂移静默降级、假热更新、静态真源分叉 |
| **游戏 DS / 场景桥** | `tools/<proj>check` | 热路径禁导入日志/遥测 SDK 或 stdout、CGO `//export` 禁同步 `Sleep`、DS 禁直连 DB/Redis 驱动、禁 `os.Exit`/`log.Fatal`/`signal.Notify` 或接管宿主信号框架 | 帧率抖动、阻塞 V8/主循环、存储凭据泄漏、绕过优雅排空 |
| **存储与幂等 DDL** | `tools/<proj>check` / schema 检查 | 禁 `AUTO_INCREMENT`、单列整数 `id` 与分配型序号、禁物理外键、禁两列 key+JSON KV 表；幂等回执表禁裸 `op_id` 单列主键、**复合业务键与派生标识列宽下限（≥ 128B 防 MySQL `1406`）**、必带清理时间列与前导索引 | 分片/重建不可复现、跨租户串台、派生键超长不可重试失败、回执表无限膨胀 |

> 高性能后台与游戏 DS 的完整规矩体系与 G0→G3 落位清单，分别见 [profile-high-perf-backend.md](profile-high-perf-backend.md) 与 [profile-game-ds.md](profile-game-ds.md)。

## 单元测试约定

- **目录与命名**：遵循 Go 默认惯例，`*_test.go` 与被测文件同目录；测试对外契约优先使用外部测试包 `package foo_test`。
- **依赖替换**：优先使用标准库 `testing` + Table Driven Tests（`t.Run`）；repo 依赖优先用包内 `Memory` 实现或测试内轻量 fake，避免重度 mock 框架。
- **并发、时间与缓存**：关键并发路径需跑 `go test -race ./...`；集成回归加 `-count=1` 避免命中测试缓存；**涉及过期/冷却/时间窗口的单测必须注入确定性时钟**，禁止依赖真实墙钟或 `time.Sleep` 制造 flaky 测试；需要真实外部存储的用例通过环境变量隔离专用测试库，并在文档中注明跳过条件。
- **L1 运行期预算单测（高性能路径）**：高频读写接口通过轻量 GORM/DB callback 统计单次请求 SQL 数并设硬预算上限；游戏 DS 或编码热路径使用 `testing.AllocsPerRun` 锁死分配次数上限，防止性能退化。

## 统一门禁入口（`Makefile` 与并行 Hooks）

推荐在根目录提供统一 `Makefile`，将格式化、生成物校验、静态门禁、非 Go 脚本测试与单元测试收口为单一 `make check` 命令，供本地提交前与 CI 共用。多模块大仓（`go.work`）推荐通过并行调度脚本（如 `scripts/run_gates.py`）并发跑各模块 `golangci-lint`（`--allow-parallel-runners`）与 `go list ./...`（`GOWORK=off` 验模块边界），在常用 `make` 入口静默启用 `.githooks`，并对改动门禁自身代码的提交强制执行墙钟耗时预算（如 `15s`）：

```makefile
.PHONY: fmt fmt-check gen gen-check lint test check

fmt:
	# 格式化源码 / proto 等

fmt-check:
	# 校验格式无差异（CI）

gen:
	# 执行代码生成（proto / wire / sqlc 等）

gen-check:
	# 校验生成工具版本、重新生成并用 git diff --exit-code 验证无漂移

lint:
	# 1. 运行项目统一检查器及文档自检（如 go run ./tools/<proj>check -root . && go run ./tools/<proj>check -root . -docs-check）
	# 2. 运行 golangci-lint run -c .golangci.yml --timeout 5m ./...

test:
	go test ./...

check: fmt-check gen-check lint test
```

## 可观测性建议

- 日志框架：`log/slog`（标准库）或 `zap`（及框架封装）。
- 上下文透传：业务函数首参统一为 `ctx context.Context`，异步任务必须继承上下文并带 panic recover；通过 `forbidigo`（禁根 ctx、无 ctx HTTP 请求、无 ctx 业务日志）与统一检查器（禁裸 `go`）在 L0 锁死。
