# 使用指南

本文面向日常使用 `veri` 的用户，涵盖零密钥网页提取、API Key 配置、检索/提取/问答命令速查、AI Agent 接入以及升级、卸载与故障排查。

- [零密钥开箱体验](#零密钥开箱体验)
- [配置 API Key](#配置-api-key)
- [常用命令速查](#常用命令速查)
- [接入 AI Agent](#接入-ai-agent)
- [升级、卸载与常见问题](#升级卸载与常见问题)

## 零密钥开箱体验

提取普通网页与 GitHub 页面（`veri fetch`）**无需任何 API Key**，安装完成后即可直接使用：

```bash
# 提取普通网页正文为干净 Markdown
veri fetch https://go.dev/doc/go1.27

# 结构化读取 GitHub 仓库、源码文件（支持行号范围）及 Issue、PR、Discussion、Commit、Release 列表与详情
veri fetch https://github.com/modelcontextprotocol/go-sdk
veri fetch https://github.com/modelcontextprotocol/go-sdk/issues
veri fetch https://github.com/modelcontextprotocol/go-sdk/blob/main/README.md#L1-L40
```

## 配置 API Key

启用联网检索与云端增强提取只需配置任意 1 个检索源密钥；启用联网问答则需配置问答源密钥并开启 `ask.enabled`。配置多个后，某个服务商遇限流、超时或报错会自动切到下一个。

### 快速配置

使用 `veri key set <provider>` 交互式写入密钥：

```bash
# 1. 任选 1 个或多个厂商标识执行，按提示粘贴密钥并回车，例如：
veri key set deepseek
veri key set tencent_wsa

# 2. 查看全部可用标识、凭据来源与已启用的源
veri key list
veri providers

# 3. 检查本机配置与网络环境；加 --live --yes 可对已启用检索源发起 1 次最小真实请求验证
veri doctor
veri doctor --live --yes
```

> 安全约束：`veri key set` 禁止通过位置参数传入明文密钥，避免凭据残留到 Shell 历史。

### 支持的厂商与申请入口

| 标识 | 能力 | 免费额度 | 官方入口 |
| --- | --- | --- | --- |
| `deepseek` | 搜索、提取、问答（默认关闭） | 无免费档（搜/抓 ¥5 / 千次；问答按 Token 计费） | [DeepSeek 开放平台](https://platform.deepseek.com/api_keys) |
| `keenable` | 搜索、提取 | 10 万次/月（免绑卡） | [Keenable Console](https://app.keenable.ai/console/api-keys) |
| `zhihu` | 搜索 | 实名约 5,000 次/天（两池独立） | [知乎数据开放平台](https://developer.zhihu.com/profile) |
| `exa` | 搜索、提取 | $10/月 + 新人礼 $10（免绑卡） | [Exa Dashboard](https://dashboard.exa.ai/api-keys) |
| `tinyfish` | 搜索、提取 | 搜 12,000 + 抓 1,000 次/天（免绑卡） | [TinyFish Console](https://agent.tinyfish.ai/api-keys) |
| `tencent_wsa` | 搜索 | 2,000 次/月（全版本通用） | [腾讯云联网搜索控制台](https://console.cloud.tencent.com/wsa) |
| `tavily` | 搜索、提取 | 1,000 credits/月（免绑卡） | [Tavily Dashboard](https://app.tavily.com) |
| `brave` | 搜索 | $5/月（约 1,000 次，需绑卡） | [Brave Search API](https://api-dashboard.search.brave.com) |
| `linkup` | 搜索、提取 | 补满至 $20/月（职业邮箱免绑卡） | [Linkup Console](https://app.linkup.so) |
| `parallel` | 搜索、提取 | 赠金最高 $80（免绑卡）+ 绑卡 $5/月 | [Parallel Platform](https://platform.parallel.ai) |
| `firecrawl` | 搜索、提取 | 1,000 credits/月（免绑卡，可自托管） | [Firecrawl Dashboard](https://www.firecrawl.dev/app/api-keys) |
| `xai` | 问答 | 按量付费 | [xAI Console](https://console.x.ai) |
| `openai` | 问答 | 按量付费 | [OpenAI Platform](https://platform.openai.com) |
| `anthropic` | 问答 | 按量付费 | [Anthropic Console](https://console.anthropic.com) |

> 能力仅标注「问答」的厂商用于按需开启的 `ask`，不参与联网检索与网页提取。

#### 特殊厂商说明

| 标识 | 配置说明 |
| --- | --- |
| `zhihu` | 在知乎控制台复制 **Access Secret**，执行 `veri key set zhihu` 即可同时启用 `zhihu`（站内问答/专栏）与 `zhihu_web`（中文全网），两池配额独立 |
| `tencent_wsa` | 需在腾讯云 WSA 控制台创建专属的 **WSA 服务 API Key**，不要填写腾讯云主账号的 `SecretId` / `SecretKey` |
| `firecrawl` | 使用开源自托管实例无需 API Key，直接执行 `veri config set providers.firecrawl.base_url <url>` 即可启用 |
| `openai` | 默认走 OpenAI Responses API；也可切换 `wire_api = "chat_completions"`、`auth_header` 或 `web_search_tool = "none"` 对接 Azure APIM、OpenRouter 等兼容网关与中转 |
| `anthropic` | 通用 Anthropic Messages 协议源，支持官方 Claude，也可通过 `base_url`、`auth_header`、`web_search_tool` 与模型覆写对接第三方中转 |
| `github`（可选） | 非检索源；仅用于 `veri fetch` 提高 GitHub API 每小时限额及访问授权私有仓库，执行 `veri key set github` 配置（[GitHub Tokens](https://github.com/settings/tokens)） |

<details>
<summary>展开查看详细资费、适用场景与隐私说明（核实于 2026-11）</summary>

| 标识 | 免费额度与参考价格 | 适用场景与注意 |
| --- | --- | --- |
| `deepseek` | 无免费档；Search 与 Fetch 均 **¥5 / 1,000 次成功请求（¥0.005/次）**，失败与空结果不计费；问答按 Token 计费 | 中英文主力检索、Markdown 提取与联网问答（搜 100 QPS / 抓 25 QPS） |
| `keenable` | **10 万次/月免费免绑卡**（搜/抓各计 1 次）；超额 $4 / 1,000 次（$0.004/次） | 超大免费月额通用检索与提取；默认策略留存查询与结果 |
| `zhihu` / `zhihu_web` | 按实名控制台配额发放（每日 00:00 重置；社区实测实名后全网与站内两池独立，各约 5,000 次/天，未实名约 10 次/天） | 配 1 把 `zhihu` 密钥同时启用两源：`zhihu`（站内问答/专栏，中文 `-F` 默认纳入、`-s zhihu.com` 优先）与 `zhihu_web`（中文全网，`auto` 优先于站内） |
| `exa` | **$10/月免费免绑卡**（每月 1 日重置）+ 新人礼 $10；超额 `auto` 搜 $7 / 1,000 次（$0.007/次，`lite` $0.004/次、`deep` $0.012/次）、抓 $1 / 1,000 页（$0.001/页） | 英文技术文档、语义检索与 PDF/正文提取；响应直接返回实收账单 |
| `tinyfish` | **免费免绑卡**：搜 12,000 次/天、抓 1,000 页/天（00:00 UTC 重置） | 中英文检索、学术论文与服务端 SPA / JS 动态渲染及 PDF 提取 |
| `tencent_wsa` | **2,000 次/自然月全版本通用免费**（按账号重置，以控制台为准）；超额按版本 ¥14 / ¥20 / ¥26 / 1,000 次（极速 ¥0.014、标准 ¥0.020、旗舰 ¥0.026/次，失败不计费） | 中文资讯、政务、学术与财经检索（需创建 WSA 服务 API Key） |
| `tavily` | **1,000 credits/月免费免绑卡**（`basic` 搜 1 credit/次、`advanced` 2 credits/次；提取每 5 页 1 credit）；按量 $8 / 1,000 credits（$0.008/credit） | AI Agent 通用、新闻与财经检索，支持动态渲染与 PDF 提取 |
| `brave` | Search 计划 **$5/月免费（约 1,000 次，需绑卡）**；超额 $5 / 1,000 次（$0.005/次） | 独立全球索引与大模型上下文摘要（`llm/context`）极速检索 |
| `linkup` | **每月自动补满至 $20**（职业邮箱免绑卡，公共邮箱需绑卡解锁；约 4,000 次 `fast` 搜，失败/无结果不计费）；超额 `fast`/`standard` 搜 $5 / 1,000 次（$0.005/次，`deep` $0.05/次）、抓 $0.001–$0.01/页 | 英文检索、HTML/PDF 与按需 JS 渲染提取（默认 `fast` 防误触高价） |
| `parallel` | **注册赠金最高 $80（免绑卡，按邮箱域名分档，企业/工作邮箱高档、公共邮箱通常较低）**，绑卡另享 **$5/月免费**；超额 `turbo`/`fast` 搜与 Extract 均 $1 / 1,000 次（$0.001/次），`basic`/`advanced` $5 / 1,000 次（$0.005/次） | 英文与通用检索、域名/路径前缀过滤及 JS/PDF 提取；标准条款允许去标识化用于模型训练 |
| `firecrawl` | **1,000 credits/月免费免绑卡**（1,000 页抓或 500 次搜，PDF 按页扣点）；支持开源免费自托管 | 高难反爬、动态渲染与自托管提取主力（`proxy=auto` 不加价） |
| `xai` | 按 Token 与联网调用按量计费（响应直接返回实收账单） | 联网问答，支持网页与 X 检索、原生域名/账号/日期过滤，并兼容第三方中转 |
| `openai` | 按 Token 与联网搜索按量计费（以官方或中转控制台为准） | 联网问答，默认 Responses API（支持域名白/黑名单），可切 Chat Completions 对接兼容网关或中转 |
| `anthropic` | 按 Token 与联网搜索按量计费（以官方或中转控制台为准） | 联网问答，官方支持域名与路径前缀过滤，并兼容第三方中转 |
| `github`（可选） | 公开接口免令牌免费；配置 Token 提高每小时限额并可访问授权私有仓库 | 结构化读取仓库、源码行范围、Issue、PR、Discussion、Commit 与 Release |

> 以上免费额度与参考价格核实于 2026-11，上游资费、活动配额与适用条件随时可能调整，请以各官方控制台与定价页为准；`veri` 源码不内置刊例单价，仅在上游返回账单或用户配置 `price_*` 时估算成本。

</details>

### 选型搭配

- **零成本免绑卡起步**：中文推荐 `keenable` + `zhihu` + `tencent_wsa`（2,000 次/月）；英文与网页提取推荐 `keenable` + `exa` + `tavily` + `parallel`（有职业邮箱加配 `linkup`），复杂反爬页面补 `firecrawl`（或开源自托管）。
- **低价高质主力**：中文推荐 `deepseek`（极速低价，失败与空结果不计费）搭配 `zhihu`（一把密钥同时启用 `zhihu` 站内与 `zhihu_web` 全网，两池配额独立）；英文推荐 `parallel`（`fast` 模式检索与提取均 $1 / 1,000 次，配合 `exa` 做高精补充）。
- **联网问答（按需开启）**：推荐 `xai`（全网检索与 X 动态），或用 `xai` / `openai` / `anthropic` 对接第三方中转；官方 `deepseek` 问答需开启 `providers.deepseek.ask_enabled`。
- **隐私敏感场景**：`keenable` 默认留存查询与结果、`parallel` 标准条款允许去标识化用于模型训练，处理敏感查询时可执行 `veri config set providers.keenable.enabled false` 按需禁用或切至其他源。

### 进阶密钥管理

```bash
# 同厂商追加多把密钥并自动去重（默认覆盖，多把也可用逗号分隔）
veri key set deepseek -a

# 从标准输入写入、从 .env 批量导入，或加密迁入 config.toml 明文密钥
printf '%s' "$EXA_API_KEY" | veri key set exa
veri key import .env
veri key import --from-config

# 保存供 custom_headers 引用的自定义加密凭据（如网关 Token）
veri key set vault:cf_aig_token

# 移除已保存密钥，或临时禁用单个已配置的源
veri key unset deepseek
veri config set providers.keenable.enabled false
```

- **安全与预览**：`veri config set` 拒绝向 `api_key` / `token` 写入明文；迁入 `config.toml` 明文密钥前可先加 `--dry-run` 预览。
- **配置文件**：运行 `veri config init` 生成 `config.toml` 参考模板；环境变量与完整配置见[配置说明](./configuration.md)。

## 常用命令速查

### 联网检索

直接执行 `veri "<查询词>"` 等价于 `veri search "<查询词>"`：

```bash
# 基础搜索（默认返回 8 条摘要，按已配置检索源链路自动执行）
veri "golang mcp sdk official"

# 限定时间范围、站点与返回条数
# -t 支持 day|week|month|year、7d|3m、YYYY-MM-DD.. 或精确区间 YYYY-MM-DD..YYYY-MM-DD
veri search "go 1.27 release notes" -t 6m -s go.dev -n 5

# 排除指定站点并限定语言
veri search "kubernetes gateway api" -x medium.com --lang en -n 6

# 指定结果详略级别：snippet（精简）/ summary（默认）/ content（含正文）
veri search "sqlite wal checkpoint" -d content -n 3

# 强制指定单一检索源（不自动切换），或按指定顺序回退
veri search "rust async traits" -p exa
veri search "rust async traits" -p exa,tavily

# 传递厂商扩展参数（-o key=value，可多次指定；仅属单一源时自动路由，无需另传 -p）
veri search "go 并发" -o zhihu.sort=VoteUpCount:desc

# 多源并发融合去重（不传 -p 时自动按中英文选取最多 3 个已启用源）
veri search "raft leader lease" -F
veri search "raft leader lease" -F -p deepseek,exa,parallel,brave

# 输出结构化格式，便于脚本与管道联动（支持 md / json / jsonl / urls）
veri search "go 1.27" -n 5 --json
veri search "go 1.27" -n 3 --format urls

# 若开启了 CLI 搜索缓存，单次跳过缓存请加 --no-cache
veri search "go 1.27" --no-cache
```

### 网页与 GitHub 正文提取

```bash
# 基础抓取（优先 GitHub 读取器与已配置的云端提取源，未配置或失败时自动回退本地提取）
# CLI 默认缓存整页 15 分钟（~/.cache/veri），后续 --section / --match / --offset 续读不重复抓网
veri fetch https://example.com/article

# 长文按标题章节截取，或按关键词定位相关段落与代码行窗口（两者可组合使用）
veri fetch https://example.com/docs --section "Authentication"
veri fetch https://example.com/docs --match "Retry-After"
veri fetch https://example.com/docs --section "Rate Limits" --match "429"

# 限制单次输出字符数并分段续读（截断时 stderr 会附带大纲与续读参数）
veri fetch https://example.com/long-doc --max-chars 12000
veri fetch https://example.com/long-doc --max-chars 12000 --offset 12000

# 显式指定提取源顺序（单值禁用回退；与 --strategy 互斥）
veri fetch https://example.com/article -p exa,local

# 绕过缓存强制实时抓取并刷新本地缓存，或仅本地直连
veri fetch https://example.com/status --fresh
veri fetch https://example.com/article --strategy local_only

# 批量并发抓取（单次最多 10 个 URL；支持多参数或通过 '-' 从标准输入逐行读取）
veri fetch https://go.dev/doc/go1.27 https://github.com/modelcontextprotocol/go-sdk
veri search "go 1.27 release" -n 3 --format urls | veri fetch -

# 查看缓存状态与清理本地缓存
veri cache info
veri cache clear
```

### 联网问答（ask）

联网问答默认关闭，按需开启后使用：

```bash
# 启用联网问答（同时开启 CLI 与 MCP；也可单独设置 ask.cli.enabled / ask.mcp.enabled）
veri config set ask.enabled true

# 快速联网问答（按语种自动路由并附带编号来源链接）
veri ask "Go 1.27 有哪些核心新特性？"

# 深度思考与多轮检索（耗时与 Token 用量更高；传入单一源专属 -o 时自动路由，可省略 -p）
veri ask --depth deep "比较 MCP 与 A2A 协议设计差异"
veri ask --depth deep -o openai.effort=high "分析 Go 1.27 内存分配优化"

# 域名与时间过滤（原生支持直接透传；不支持时自动转为提示词约束并核查引用）
veri ask -s go.dev -t 30d --json "Go 近期安全修复"
veri ask --strict -s go.dev "仅使用原生支持域名过滤的问答源"

# 按扩展参数自动路由至对应服务商（如通过 xAI 检索指定 X 账号动态，自动仅查 x 渠道并原生过滤日期）
veri ask -o xai.handles=golang -t 30d "Recent @golang posts"

# 将已引用 URL 管道交给 veri fetch 读取原文核实
veri ask -q --format urls "Go 1.27 新特性" | veri fetch -
```

#### 接入第三方中转与兼容网关

支持对接 New-API、OpenRouter、Cloudflare AI Gateway 等第三方中转与兼容网关，按中转支持的接口协议选择对应服务商（勿跨协议混配，避免搜索参数不兼容）：

- **xAI `/responses` 中转** → 使用 `xai`
- **OpenAI `/responses` 或 `/chat/completions` 中转** → 使用 `openai`
- **Anthropic `/messages` 中转** → 使用 `anthropic`

```bash
# 通用 3 步（以 xai 为例；openai / anthropic 替换标识即可）
# 1）写入中转 API Key
veri key set xai
# 2）设置中转接口地址
veri config set providers.xai.base_url https://relay.example/v1
# 3）按中转上的实际模型名设置（可选；deep 模式改为 deep_model）
veri config set providers.xai.quick_model grok-4.5

# 仅当使用 openai 且中转不支持默认 /responses 接口时，按需补充：
# 4）切换为 Chat Completions 协议（可选）
veri config set providers.openai.wire_api chat_completions
# 5）关闭联网搜索参数（可选：中转不支持该参数或模型自带联网时执行）
veri config set providers.openai.web_search_tool none
```

- **验证生效**：运行 `veri providers` 核对端点（首次使用先开 `veri config set ask.enabled true`）。
- **额外请求头**：用 `veri key set vault:<name>` 加密保存并在 `config.toml` 的 `custom_headers` 中引用（见[配置说明](./configuration.md#3-mcp-服务端网络与单源参数)）。
- **切回官方**：用 `veri config unset <配置项>` 恢复默认（如 `providers.xai.base_url`），按需用 `veri key set <provider>` 换回官方密钥。

## 接入 AI Agent

### MCP 服务端

`veri mcp` 提供标准 stdio MCP 服务，默认暴露 `web_search` 与 `web_fetch` 工具并自带进程内短时缓存；如需开启 `web_ask`，配置至少一个问答源密钥并执行 `veri config set ask.enabled true`（或仅开 MCP：`veri config set ask.mcp.enabled true`）后重启客户端即可。

执行以下命令导出配置片段并粘贴到支持 MCP 的客户端配置中：

```bash
veri mcp config              # 使用 PATH 中的 veri
veri mcp config --full-path  # 客户端无法继承 PATH 时，输出二进制绝对路径
```

导出的基础配置如下：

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

未全局安装时，也可通过 `npx` 直接启动 MCP 服务：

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

已在 `~/.config/veri/` 通过 `veri key set` 保存密钥时，MCP 配置中无需重复填写明文 `env`；如在 MCP 配置中显式传入 `env`，将以传入的环境变量为准。

### Agent Skill

为支持命令行调用的编码 Agent 提供检索、提取与问答指引（可配合 CLI 或 MCP 使用）。推荐通过 [`npx skills`](https://skills.sh) 为各类 AI Agent 统一全局安装与更新：

```bash
npx skills add maybk/veri -g
```

离线或无 Node.js 环境下，可使用内置命令直接安装：

```bash
veri skill install            # 安装到用户目录 ~/.agents/skills/veri/SKILL.md
veri skill install --project  # 安装到当前工作目录 .agents/skills/veri/SKILL.md
veri skill install --force    # 覆盖更新已存在的 SKILL.md
veri skill print              # 直接输出内置 SKILL.md 原文
```

## 升级、卸载与常见问题

### 升级版本

**一键脚本或手动下载安装**

```bash
veri update --check           # 仅检查是否存在新版本
veri update                   # 下载官方发布包、校验 SHA-256 并原地升级
```

网络受限时可通过 `--mirror <https-prefix>` 或环境变量 `VERI_UPDATE_MIRROR` 指定归档下载镜像前缀。

**包管理器安装**（请使用对应包管理器升级，避免覆盖托管目录）

```bash
npm install -g @maybk/veri@latest   # npm（macOS / Linux / Windows）
brew upgrade veri                   # Homebrew（macOS / Linux）
scoop update veri                   # Scoop（Windows）
mise upgrade npm:@maybk/veri        # mise（或 mise upgrade github:maybk/veri）
```

### 卸载

**一键脚本或手动下载安装**

```sh
# macOS / Linux（默认仅移除 ~/.local/bin/veri，保留本地配置、密钥与缓存）
curl -fsSL https://raw.githubusercontent.com/maybk/veri/main/scripts/uninstall.sh | sh

# 预览将删除的项目，或一并清理 ~/.config/veri 与 ~/.cache/veri
curl -fsSL https://raw.githubusercontent.com/maybk/veri/main/scripts/uninstall.sh | sh -s -- --dry-run
curl -fsSL https://raw.githubusercontent.com/maybk/veri/main/scripts/uninstall.sh | sh -s -- --purge
```

```powershell
# Windows（PowerShell，默认移除 veri.exe 与脚本写入的用户 PATH，保留配置、密钥与缓存）
irm https://raw.githubusercontent.com/maybk/veri/main/scripts/uninstall.ps1 | iex

# 预览或一并清理 %USERPROFILE%\.config\veri 与 %LOCALAPPDATA%\veri\cache
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/maybk/veri/main/scripts/uninstall.ps1))) -DryRun
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/maybk/veri/main/scripts/uninstall.ps1))) -Purge
```

若安装到自定义目录，可通过 `--bin-dir <dir>`（Windows：`-InstallDir <dir>`）或环境变量 `VERI_INSTALL_DIR` 指定。

**包管理器安装**

```bash
npm uninstall -g @maybk/veri        # npm（pnpm / bun 使用 remove -g）
brew uninstall veri                 # Homebrew（macOS / Linux）
scoop uninstall veri                # Scoop（Windows）
mise uninstall npm:@maybk/veri      # mise（或 mise uninstall github:maybk/veri）
```

**可选数据与集成清理**

- **配置与加密密钥**：`~/.config/veri`（Windows：`%USERPROFILE%\.config\veri`）。
- **本地磁盘缓存**：`~/.cache/veri`（Windows：`%LOCALAPPDATA%\veri\cache`；也可先执行 `veri cache clear`）。
- **Agent Skill**：`npx skills remove veri -g`（离线安装则删除 `~/.agents/skills/veri`）。
- **MCP 客户端**：从宿主配置的 `mcpServers` 中手动移除 `"veri"` 条目。

### 常见问题

- **提示未配置可用检索或问答源**：运行 `veri providers` 确认对应服务商已启用（`xai` / `openai` / `anthropic` 仅用于按需开启的 `ask`，不参与检索）；若仅在当前终端执行过 `export ...`，新开终端不会保留，建议改用 `veri key set <provider>` 持久化。
- **单源报错、超时或触发限流**：运行 `veri doctor --live --yes` 定位具体服务商的鉴权或连通性问题；配置 2 个及以上检索服务商后，某个出错时会自动切换至下一个。
- **动态渲染页面（SPA / JS）或反爬页面抓取不全**：纯本地提取不运行浏览器脚本；配置支持动态渲染与抗反爬的云端提取源（`firecrawl`、`parallel`、`linkup`、`tavily`、`tinyfish`）后，默认策略会自动优先使用云端提取并在遇拦截页时自动升档。
- **代理与透明代理（TUN）环境**：自动遵循 `HTTPS_PROXY` / `HTTP_PROXY` / `NO_PROXY`，也可在 `config.toml` 的 `network.proxy` 显式配置；默认兼容常见透明代理与双栈 TUN Fake-IP，可用 `veri doctor` 检查或通过 `network.fake_ip_cidrs` 固定网段。
- **标准退出码（便于脚本判断）**：`0` 成功 · `1` 内部错误或诊断未通过 · `2` 参数或配置错误 · `3` 密钥缺失/失效、功能未开启或配额不足 · `4` 限流/超时等临时故障 · `5` 目标不存在或被安全策略拦截 · `130` 用户中断。

## 进一步阅读

- [配置说明](./configuration.md)：自定义路由链、`ask` 开关、缓存、代理、完整配置项与安全机制。
- [服务商与路由说明](./providers.md)：服务商技术能力矩阵、路由模式、提取策略与 `-o key=value` 扩展参数。
- [项目架构与目录结构](../dev/architecture.md)：整体架构与模块边界说明。
