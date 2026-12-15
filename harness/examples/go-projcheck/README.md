# go-projcheck — 单一入口自研静态门禁骨架

纯 Go 标准库（零第三方依赖），可直接拷贝改造为项目内 `tools/<proj>check`，完整示范：

- **`internal/checkkit` 共用基建**：文件遍历（跳过生成代码）、AST 解析缓存、有因豁免（`//projcheck:allow <rule-id> <原因>`，拒绝空原因、敷衍词与未使用豁免）、棘轮基线（新增阻断、存量减少时强制收缩）与空扫描保护（`exit 2`）。
- **`internal/rules` 三条示范规则**：
  1. `ctx/bare-go-must-recover`：裸 `go` 协程必须具备顶层 `defer recover()` 兜底
  2. `dead/unused-internal-iface-method`：`internal/` 接口方法在生产代码零调用时告警（排除 `memory` 测试替身）
  3. `obs/no-bare-err-passthrough`：拦截 `if err != nil { return ..., err }` 无上下文裸透传（配合棘轮基线）

```bash
go test -race ./...
go run . -list
```
