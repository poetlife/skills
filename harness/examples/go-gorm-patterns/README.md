# go-gorm-patterns — 真实 GORM 生产级模式示例

基于真实 `gorm.io/gorm` 与纯 Go `glebarez/sqlite`（零 CGO 内存库），可直接拷贝复用的两个高价值持久化模式：

1. **`scanpages/`**：泛型键集翻页 `ScanPages[T]`，每页从独立 `gorm.Session` 派生，避免上一页游标 `WHERE` 污染下一页查询。
2. **`withintx/`**：`WithinTx(txCtx)` 轻量事务会话 + **GORM `Before` Callback 0ms 防逃逸守卫**（携带活跃 `txCtx` 的 SQL 若逃逸到非事务连接池立即报错，嵌套 `WithinTx` 立即报错）+ 窄关系型 DAO。

```bash
go test -race ./...
```
