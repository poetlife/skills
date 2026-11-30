# Go 项目规范

本 reference 定义 Go 项目的代码规范、静态门禁（L0）、测试与统一检查入口。适用于单模块项目与多模块大仓（`go.work`）。

## 模块与目录约定

- **单模块项目**：根目录放 `go.mod`，私有业务放 `internal/`，对外包放 `pkg/`，可执行入口放 `cmd/<app>/`。
- **多模块大仓（`go.work`）**：根目录只放 `go.work`，业务服务位于 `services/<svc>/` 且各自拥有独立 `go.mod` 与私有 `internal/`；跨服务公共契约放 `api/`、公共库放 `pkg/`、数据模型/迁移放 `db/`、自研检查与研发工具放 `tools/`。
- **依赖方向显式单向**：`services/* → pkg → api`、`services/* → db`；`internal/entity`（领域层）保持纯净，不依赖传输层（pb/HTTP/RPC 框架）与存储实现（db/ORM）。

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
| **错误链完整性** | `errorlint` | 禁 `fmt.Errorf("%v", err)`、禁 `err == ErrXxx` 与裸类型断言 | 丢 `%w` 导致业务拒绝被误判为 500 |
| **分层与 SSOT 入口** | `depguard` + `forbidigo` | `entity` 禁依赖 ORM/pb/RPC 框架、跨服务模型隔离、禁绕开统一启动器/错误包/密码哈希包 | 分层腐化、绕开公共安全与拦截链 |
| **受控并发与裸构造** | `tools/<proj>check`（AST） | 禁裸 `go`（强制带 recover/trace 封装）、禁 `&http.Client{}` / `new(http.Client)` 零值构造 | 协程 panic 崩进程、绕开出站监控 |
| **同包数据流溯源** | `tools/<proj>check`（AST） | 跨服 `New*ClientProxy` 必挂统一 `ClientOptions()`；Redis 键/频道参数必溯源到命名空间构造函数 | 漏出站 Filter、多环境 Redis 串键 |
| **跨模块架构与死导出** | `tools/<proj>check` | `internal/` 一级目录白名单与层间单向依赖、非 `repo` 禁直连存储驱动、全仓不可达导出符号清理 | 平行中间层蔓延、死代码堆积 |
| **跨工件契约一致性** | `tools/<proj>check` | proto 声明的 RPC 必有注册与实现（解析失败禁静默跳过）；配置 YAML 下游 callee ↔ 生成桩 `ServiceName`；热更配置字段必有运行期热读路径 | 调用落空、配置拼写漂移静默降级、假热更新 |
| **存储与幂等 DDL** | `tools/<proj>check` / schema 检查 | 禁 `AUTO_INCREMENT` 与整数代理主键、禁物理外键、禁两列 key+JSON KV 表；幂等回执表禁裸 `op_id` 单列主键、限列宽、必带清理时间列与前导索引 | 分片/重建不可复现、跨租户串台、回执表无限膨胀 |

## 单元测试约定

- **目录与命名**：遵循 Go 默认惯例，`*_test.go` 与被测文件同目录；测试对外契约优先使用外部测试包 `package foo_test`。
- **依赖替换**：优先使用标准库 `testing` + Table Driven Tests（`t.Run`）；repo 依赖优先用包内 `Memory` 实现或测试内轻量 fake，避免重度 mock 框架。
- **并发与缓存**：关键并发路径需跑 `go test -race ./...`；集成回归加 `-count=1` 避免命中测试缓存；需要真实外部存储的用例通过环境变量隔离专用测试库，并在文档中注明跳过条件。

## 统一门禁入口（`Makefile`）

推荐在根目录提供统一 `Makefile`，将格式化、生成物校验、静态门禁与测试收口为单一 `make check` 命令，供本地提交前与 CI 共用：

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
