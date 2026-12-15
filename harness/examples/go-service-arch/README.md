# go-service-arch — Go 微服务四层骨架参考工程

零第三方依赖、可直接 `go test -race ./...` 编译验证的微服务参考骨架，演示：

1. **标准四层单向依赖**：`cmd/server → ingress → service → repo → entity`
2. **包入口文件约定（Go 版 `mod.rs`）**：多文件包打开目录先读 `service.go` / `api.go` / `impl.go` 即可一眼看清包职责、必选依赖与对外契约（小包不硬拆、注释不手抄文件列表）
3. **DDD 子包拆分与薄门面**：`service/billing` 与 `service/batch` 彼此零互引，由顶层 `service.Facade` 匿名嵌入暴露
3. **共享单调锁序守卫**：`repo/lockorder` 由 `persist/` 与 `memory/` 共用，内存单测即可拦截逆序加锁
4. **`WithinTx(txCtx)` + 窄 DAO**：`repo/txctx` 隐式透传事务会话，零底层驱动类型泄露到 `service`
5. **有界分页 + 检查点续跑 + 单条毒丸隔离**：`service/batch` 区分确定性毒丸与瞬时故障
6. **生产接入边界**：`ingress` 收紧必选依赖契约、维护门禁拦截存量会话并放行 `/api/logout`、只读探针与 `127.0.0.1` Admin 端口物理隔离

```bash
go test -race ./...
```
