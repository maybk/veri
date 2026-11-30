<div align="center">

# veri

<p>
  <strong>面向 AI Agent 和开发者的多源联网检索、网页 Markdown 提取与联网问答工具</strong><br>
  纯 Go 单二进制，零运行时依赖，同时提供 <strong>CLI</strong>、<strong>MCP Server</strong> 与 <strong>Agent Skill</strong>
</p>

**简体中文** · **[English](./README.en.md)** &nbsp;|&nbsp; **[使用指南](./docs/zh/guide/usage.md)**

![Go](https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white)
![MCP](https://img.shields.io/badge/MCP-stdio-4A5568)
![macOS](https://img.shields.io/badge/macOS-13.0+-000000?logo=apple&logoColor=white)
![Windows](https://img.shields.io/badge/Windows-10%2F11-0078D6?logo=windows&logoColor=white)
![Linux](https://img.shields.io/badge/Linux-Static-FCC624?logo=linux&logoColor=black)

<br>

<img src="assets/demo-zh.svg" alt="veri 终端演示" width="880">

</div>

---

## 📦 下载与安装

### 让 AI 帮你安装

把下面这句话直接发给你的 AI Agent（Claude Code、Cursor、Codex、Cline 等）：

```text
帮我安装并配置 veri：https://raw.githubusercontent.com/maybk/veri/main/llms-install.md
```

### 一键脚本安装

**macOS / Linux**

```sh
curl -fsSL https://raw.githubusercontent.com/maybk/veri/main/scripts/install.sh | sh
```

**Windows（PowerShell）**

```powershell
irm https://raw.githubusercontent.com/maybk/veri/main/scripts/install.ps1 | iex
```

### 包管理器安装

**npm（macOS / Linux / Windows）**

```bash
npm install -g @maybk/veri
```

**Homebrew（macOS / Linux）**

```bash
brew install maybk/tap/veri
```

**Scoop（Windows）**

```powershell
scoop bucket add maybk https://github.com/maybk/homebrew-tap
scoop install maybk/veri
```

**mise（macOS / Linux / Windows）**

```bash
mise use -g npm:@maybk/veri      # 或 mise use -g github:maybk/veri
```

<!-- WinGet 官方源 PR 待合入后启用
**WinGet（Windows）**

```powershell
winget install maybk.Veri
```
-->

### 手动下载

预编译压缩包与 `SHA256SUMS.txt` 可从 [GitHub Releases](https://github.com/maybk/veri/releases) 获取；从源码构建见[开发与构建指南](./docs/zh/dev/build.md)。

### 升级与卸载

- **升级**：脚本或手动安装执行 `veri update`；包管理器安装请使用对应包管理器升级。
- **卸载**：支持一键卸载脚本与各包管理器卸载，详见[使用指南](./docs/zh/guide/usage.md#卸载)。

## 🚀 快速开始

> [!TIP]
> 网页与 GitHub 正文提取**无需 API Key，开箱即用**；配置任意一个检索源密钥即可启用联网搜索与云端增强提取；配置问答源密钥并开启 `ask.enabled` 即可启用联网问答。完整教程与常见问题见 **[使用指南](./docs/zh/guide/usage.md)**。

### 1. 配置 API Key

通过 `veri key set <provider>` 交互式加密保存密钥，CLI 与 MCP 自动共享（[支持的厂商](./docs/zh/guide/usage.md#支持的厂商与申请入口)）：

```bash
veri key set deepseek   # 可替换为任意厂商标识（如 exa、tavily、xai、openai）
veri key list           # 查看全部可用标识与当前凭据来源
veri providers          # 查看已启用的服务商
veri config init        # 生成 config.toml 参考模板（可选）
veri doctor             # 检查本机配置与网络环境
```

### 2. 命令行使用

```bash
# 提取网页或 GitHub 仓库 / Issue / PR（无需密钥，开箱即用）
veri fetch https://github.com/modelcontextprotocol/go-sdk
veri fetch https://example.com/article --section "Authentication" --max-chars 20000

# 联网检索（需配置任意一个检索源密钥；可直接传入查询词，或通过 search 指定过滤参数）
veri "golang mcp sdk official"
veri search "go 1.27 release notes" -t 6m -s go.dev -n 5

# 多源并发融合检索与 JSON 输出
veri search "raft leader lease" --fusion -p deepseek,exa --json

# 联网问答（默认关闭，按需开启）
veri config set ask.enabled true
veri ask "Go 1.27 有哪些核心新特性？"
```

### 3. 接入 MCP 客户端

在 MCP 客户端中注册 `veri mcp`（可用 `veri mcp config` 生成配置），即可提供 `web_search`、`web_fetch` 与按需开启的 `web_ask` 工具，自动复用本机密钥：

```json
{
  "mcpServers": {
    "veri": {
      "command": "veri",
      "args": ["mcp"]
    }
  }
}
```

未全局安装时，也可通过 `npx` 直接启动：

```json
{
  "mcpServers": {
    "veri": {
      "command": "npx",
      "args": ["-y", "@maybk/veri", "mcp"]
    }
  }
}
```

### 4. 安装 Agent Skill

为编码 Agent 提供内置检索、提取与问答指引（可配合 CLI 或 MCP 使用），推荐通过 [`npx skills`](https://skills.sh) 全局安装与更新：

```bash
npx skills add maybk/veri -g
```

离线或无 Node.js 环境下，可直接使用内置命令：

```bash
veri skill install   # 写入标准 .agents/skills 目录
veri skill print     # 输出内置 SKILL.md 原文
```

## ✨ 功能特性

### 🎯 核心功能

- **多源检索与自动回退** - 内置 10+ 中英文检索服务，配置密钥即启用；支持故障自动切换、按中英文分路与多源并发融合去重
- **网页与 GitHub 正文提取** - 内置 GitHub 结构化读取器与纯 Go 本地提取器，无需密钥即可将网页与 GitHub 仓库 / Issue / PR / Release 转为干净 Markdown；配置云端提取源可扩展 JS 渲染与 PDF 提取，支持批量抓取、章节截取与关键词定位
- **联网问答与来源引用** - 按需开启 `veri ask` 与 MCP `web_ask`，支持 DeepSeek、xAI、OpenAI 与 Anthropic（兼容[第三方中转与网关](./docs/zh/guide/usage.md#接入第三方中转与兼容网关)），提供 `quick` / `deep` 两种模式并附带编号来源链接
- **统一过滤语法** - 用一套参数指定时间范围、站点包含/排除与语言条件，自动适配各服务商差异，也可按需开启严格模式
- **CLI / MCP / Skill 三合一** - 单个静态二进制同时提供命令行工具、标准 stdio MCP 服务端与 Agent Skill，开箱即用

### 🔧 安全与可靠性

- **内网隔离与代理兼容** - 本地抓取默认拦截本机、内网与云元数据地址以防范 SSRF，同时兼容透明代理（TUN）网络环境
- **防误扣费与多密钥轮换** - 请求超时或连接中断时不盲目重放，避免重复计费；支持同源多密钥轮询与故障冷却，仅在上游返回实际账单或手动配置单价时统计成本
- **本地加密与安全输出** - API 密钥本地加密存储，日志与诊断输出自动脱敏；MCP 文本输出自动包裹外部内容隔离标签，降低提示词注入风险
- **中英文界面自适应** - 终端交互按系统语言自动切换中英文，JSON 输出、MCP 协议与 `SKILL.md` 固定采用英文格式，保证机器解析稳定

## 🖥️ 支持平台

- **macOS** - macOS 13.0（Ventura）及以上，支持 Apple Silicon（`arm64`）与 Intel（`amd64`）
- **Windows** - Windows 10 / 11（`amd64` / `arm64`）
- **Linux** - 主流发行版纯静态二进制（`amd64` / `arm64`）

## 🏗️ 技术架构

- **Go 1.27+** - 纯静态单二进制编译，无外部运行时依赖
- **`modelcontextprotocol/go-sdk`** - 标准 MCP stdio 服务端与输入/输出 Schema
- **`spf13/cobra` + `BurntSushi/toml`** - 命令行解析与配置校验
- **`go-readability` + `x/net/html`** - 纯 Go 本地网页正文提取与紧凑 Markdown 转换

```text
main.go -> internal/cli | internal/mcpserver -> internal/app -> internal/router -> internal/provider/* -> internal/llmwire/* -> internal/httpx
```

## 📚 项目文档

- [使用指南](./docs/zh/guide/usage.md)
- [配置说明](./docs/zh/guide/configuration.md)
- [服务商与路由说明](./docs/zh/guide/providers.md)
- [项目架构与目录结构](./docs/zh/dev/architecture.md)
- [开发与构建](./docs/zh/dev/build.md)
- [发布指南](./docs/zh/dev/release.md)
- [更新日志](./CHANGELOG.md)

## ⚠️ 免责声明

1. **合规使用** - 请在遵守当地法律法规、目标站点服务条款及各上游 API 使用协议的前提下使用本工具。
2. **数据隐私** - 配置文件与 API 密钥仅保存在本机 `~/.config/veri/`，调用时直连已启用的对应上游接口；`veri` 自身无中转服务，也不包含任何遥测或数据收集行为。
3. **使用风险** - 检索结果、网页正文与问答内容均来自第三方公开网络或上游接口，开发者不对外部内容的准确性或调用上游接口产生的费用承担责任。

---

<div align="center">
  <p>如果这个项目对您有帮助，请给个 ⭐️ 支持一下！</p>
</div>

[![Star History Chart](https://api.star-history.com/svg?repos=maybk/veri&type=Date)](https://www.star-history.com/#maybk/veri&Date)
