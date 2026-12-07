# 跨平台目录与安全文件存储 (`clikit/storage`)

封装 macOS、Windows 与 Linux 三端配置与缓存路径解析、原子写入、私有文件与目录权限保护，以及防符号链接与 TOCTOU 的常规文件有界读取。

## 目录结构

- `doc.go`：包职责与平台依赖边界。
- `storage.go`：三端配置/缓存目录解析与 `~` 主目录展开。
- `dir.go`：私有目录按需创建加固与 `CACHEDIR.TAG` 缓存目录初始化。
- `atomic.go`：UTF-8 BOM 剥离、支持重命名前钩子的持久化原子写入与私有文件写入。
- `fsops_windows.go`：Windows 写穿原子替换、只读属性清理、瞬时锁退避重试与防重解析点目录免索引标记。
- `fsops_other.go`：类 Unix 原子重命名、父目录持久化与常规目录免索引校验。
- `lock.go`：目标文件跨进程写锁入口与锁文件生命周期。
- `lock_unix.go`：macOS / Linux 的内核文件锁。
- `lock_windows.go`：Windows 字节范围锁与重解析点检查。
- `lock_other.go`：其他平台的文件锁可用性处理。
- `regular.go`：跨平台无跟随常规文件与目录打开及有界读取入口。
- `regular_unix.go`：类 Unix 无跟随、非阻塞常规文件与目录打开。
- `regular_windows.go`：Windows 无跟随重解析点常规文件与目录打开。
- `regular_other.go`：其他平台常规文件与目录身份复核打开兜底。
- `acl_windows.go`：Windows 句柄级 NTFS Protected DACL 文件与目录收紧及宽权限检查。
- `acl_other.go`：类 Unix 句柄级私有文件（`0600`）与目录（`0700`）权限收紧及宽权限检查。

## 开发规范

- **跨平台默认路径**：未显式指定路径或环境变量时，配置三端统一落位 `~/.config/<app>/`；缓存于 macOS / Linux 落位 `~/.cache/<app>/`，于 Windows 落位 `%LOCALAPPDATA%\<app>\cache`。
- **句柄级防 TOCTOU**：敏感文件与受管目录读取、权限收紧、免索引标记及宽权限检查均基于不跟随符号链接与重解析点的句柄完成，避免路径替换竞态。
- **原子落盘**：通过同目录临时文件刷盘后原子替换并持久化目录元数据，私有文件在重命名前完成权限收紧且拒绝覆写符号链接目标；受管私有目录由调用方显式加固。

## 验证

```bash
go test -race ./clikit/storage/...
```
