# 配置加载与凭据解析 (`internal/config`)

负责跨平台配置文件路径发现、TOML 校验与未知键向前兼容诊断、环境变量覆盖合并、密钥池拆分与配置模板生成。

## 目录结构

- `types.go`：时长与防溢出可读字节单位解析器。
- `config.go`：顶层与核心功能域配置结构体（含 `[ask]`、`[mcp]` 与 `[cache]` 继承策略）及全树自动脱敏快照构造。
- `providers.go`：各内置 Provider 配置结构体与基于 `toml` 标签的凭据/权重反射访问。
- `defaults.go`：内置默认配置树。
- `paths.go`：三端配置、凭据（`secrets/` 与 `VERI_SECRETS_DIR`）及缓存目录解析。
- `load.go`：配置安全加载、未知 TOML 键收集、环境变量合并及目录与文件权限审计。
- `unknown.go`：未识别 TOML 键叶子路径归一化与编辑期原样保留校验。
- `keys.go`：配置键 Schema 反射索引、查找与拼写建议。
- `inspect.go`：单键脱敏生效值查询（含指针覆写继承）与 `config.toml` 自定义覆盖视图导出。
- `edit.go`：单键写入、移除清理、明文密钥拦截与落盘前预校验。
- `toml_edit.go`：保留注释与排版的 TOML 行级编辑、空节修剪与字面量格式化。
- `toml_scan.go`：TOML 换行/BOM 归一化、表头解析、键值赋值与多行字符串词法扫描。
- `dotenv.go`：`.env` 文件与标准输入批量加密导入及 dotenv 语法解析。
- `import.go`：`config.toml` 明文密钥加密迁入、清理预演与结果模型。
- `credentials.go`：环境变量、加密凭据库（含 `vault:<name>` 命名单值条目）与配置文件的优先级合并及多密钥脱敏。
- `headers.go`：各 Provider 自定义请求头（`custom_headers`）的 `vault:` / `env:` / 明文三模式反射解析、分级敏感脱敏、缺失引用收集与保留头/重复头校验。
- `validate.go`：枚举、数值边界、代理协议、网段与自定义单价语法校验。
- `template.go`：内嵌双语配置模板加载与 `veri config init` 原子写入。
- `templates/`：简体中文与英文的 `config.toml` 全注释参考模板。

## 开发规范

- **向前兼容与精准校验**：读取 `config.toml` 时严格校验语法与已知字段值，未知键忽略并记录诊断；显式 `config set/get/unset` 拒绝未知键名，编辑文件时须原样保留既有未知键且不引入新未知键。
- **依赖收敛**：全仓仅允许在本包导入 `github.com/BurntSushi/toml`。

## 验证

```bash
go test -race ./internal/config/...
```
