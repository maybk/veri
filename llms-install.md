# veri

> Pure-Go single-binary multi-provider web search, clean Markdown extraction, and cited answer tool (CLI, stdio MCP server, and Agent Skill).

I want you to install and configure `veri` for me. Reply in my language and execute all the steps below autonomously. Requires shell execution; if unavailable, ask me to enable it and stop.

OBJECTIVE: Install or update the native `veri` binary, configure host integration, verify zero-key extraction and local health, and hand off safe local API key and optional `ask` setup.

DONE WHEN: `veri --version` and host integration succeed, `veri fetch` returns non-empty Markdown, `veri doctor` passes (exit `0`, or exit `3` solely due to no active search/ask provider yet with healthy permissions and network), and the closing status report is delivered.

## TODO

- [ ] Step 1: Install or update the native `veri` binary
- [ ] Step 2: Configure host integration (default: Agent Skill; optional: MCP)
- [ ] Step 3: Verify zero-key extraction and `veri doctor` health
- [ ] Step 4: Report status, guide local API key setup if needed, and offer optional `ask`

## Credential Guardrail

Keep all API keys and tokens strictly on my machine: direct me to run `veri key set <provider>` in my own terminal (hidden input, encrypted in `~/.config/veri/secrets/secrets.json`, shared by CLI and `veri mcp`). Never ask for secrets in chat or write plaintext keys into CLI arguments, `config.toml`, or MCP `env` blocks.

## Step 1: Install or Update Binary

Check for an existing install:

```sh
veri --version
```

- **Exits `0`**: run `veri update`. If managed by a package manager, run or report its printed upgrade command.
- **Not found**: install the official binary:
  - **macOS / Linux**:
    ```sh
    curl -fsSL https://raw.githubusercontent.com/maybk/veri/main/scripts/install.sh | sh
    ```
    Default path: `$HOME/.local/bin/veri`. If not on `PATH`, invoke that full path in the steps below and tell me to add `$HOME/.local/bin` to `PATH`.
  - **Windows (PowerShell)**:
    ```powershell
    irm https://raw.githubusercontent.com/maybk/veri/main/scripts/install.ps1 | iex
    ```
    Default path: `%LOCALAPPDATA%\veri\bin\veri.exe`. If not on `PATH`, invoke that full path in the steps below and tell me to add `%LOCALAPPDATA%\veri\bin` to `PATH`.

**Gate**: `veri --version` exits `0` and prints the installed version.

## Step 2: Configure Host Integration

Pick the integration automatically by host:

- **Default (coding agents with shell access) — Agent Skill**: prefer `npx` when available (installs globally across detected coding agents):
  ```sh
  npx -y skills add maybk/veri -g -y
  ```
  If `npx` is unavailable or offline, run the built-in installer (writes `~/.agents/skills/veri/SKILL.md`; add `--force` when updating an existing file, or `--project` only if I ask for workspace scope):
  ```sh
  veri skill install
  ```
- **Optional — Native MCP Server** (only when I ask for MCP, for non-shell clients such as Claude Desktop, or via Cline MCP Marketplace):
  1. Run `veri mcp config --full-path` to get the stdio JSON entry with the absolute binary path.
  2. Add the `veri` entry under the host's `mcpServers` config, preserving all existing servers.

**Gate**: the chosen integration succeeds — Skill install exits `0`, and any configured MCP host file remains valid JSON with the `veri` entry added.

## Step 3: Verify Zero-Key Health

Run immediately (`veri fetch` works with zero keys; `veri doctor` reports config permissions, DNS/proxy health, active chains, `ask` status, and all provider statuses):

```sh
veri fetch --max-chars 1500 https://github.com/modelcontextprotocol/go-sdk
veri doctor
```

**Gate**: `veri fetch` exits `0` with non-empty Markdown, and `veri doctor` exits `0` — or exits `3` solely because no search/ask provider is active yet while permissions, proxy, and DNS checks are healthy. If either fails, stop and diagnose the exact blocker (PATH, proxy, or network).

## Step 4: Report & Hand Off

Deliver one concise closing report:

1. **Status**: installed `veri` version and binary path, active integration (if Skill-only, note in one line that native MCP can be wired on request for in-process caching, untrusted-content isolation tags, and tool calls without shell prompts), enabled providers, `ask` status, and Step 3 results.
2. **Search key setup** (only if no search provider is enabled yet; web search needs any 1 search key): share the table from [Provider Reference](#provider-reference), recommend 1–2 zero-card free **search** providers matching my language, and ask me to run `veri key set <provider>` in my own terminal.
3. **Optional cited Q&A (`ask`)** (only if `ask` is currently off): briefly ask whether I want to enable `veri ask` / MCP `web_ask` (off by default; uses `deepseek`, `xai`, `openai`, or `anthropic`).

EXECUTE NOW: Complete the TODO list above in order, stopping at any failed gate, until `DONE WHEN` holds.

---

## After I Reply

- **After I confirm running `veri key set <provider>`**: run `veri providers` to verify activation. Run `veri doctor --live --yes` only after I explicitly approve sending 1 minimal live request per enabled search provider.
- **Only after I confirm enabling `ask`**:
  1. Run `veri config set ask.enabled true` (or `ask.cli.enabled` / `ask.mcp.enabled` individually if I only want one surface).
  2. If no answer provider key is active yet, share the answer providers from [Provider Reference](#provider-reference), ask me to run `veri key set <provider>` locally, then verify with `veri providers`.
  3. If MCP is configured, remind me to restart the MCP host so `web_ask` appears.

## Provider Reference

| Provider ID | Capabilities | Free Tier | Portal |
| --- | --- | --- | --- |
| `deepseek` | search, fetch, ask | Paid (search/fetch ¥5 / 1k; ask per token) | https://platform.deepseek.com/api_keys |
| `keenable` | search, fetch | 100k / month (no card) | https://app.keenable.ai/console/api-keys |
| `zhihu` | search | ~5k / day verified (CN) | https://developer.zhihu.com/profile |
| `exa` | search, fetch | $10 / month + $10 signup (no card) | https://dashboard.exa.ai/api-keys |
| `tinyfish` | search, fetch | 12k search + 1k fetch / day (no card) | https://agent.tinyfish.ai/api-keys |
| `tencent_wsa` | search | 2k / month (CN) | https://console.cloud.tencent.com/wsa |
| `tavily` | search, fetch | 1k credits / month (no card) | https://app.tavily.com |
| `brave` | search | $5 / month (card required) | https://api-dashboard.search.brave.com |
| `linkup` | search, fetch | Topped up to $20 / month (work email, no card) | https://app.linkup.so |
| `parallel` | search, fetch | Up to $80 signup (no card) + $5 / month w/ card | https://platform.parallel.ai |
| `firecrawl` | search, fetch | 1k credits / month (no card, self-hostable) | https://www.firecrawl.dev/app/api-keys |
| `xai` | ask (opt-in) | Pay-as-you-go | https://console.x.ai |
| `openai` | ask (opt-in) | Pay-as-you-go | https://platform.openai.com |
| `anthropic` | ask (opt-in) | Pay-as-you-go | https://console.anthropic.com |

Notes:
- `zhihu`: copy **Access Secret** from the console; `veri key set zhihu` activates both `zhihu` (site Q&A) and `zhihu_web` (Chinese web).
- `tencent_wsa`: create a dedicated **WSA service API Key** (Tencent Cloud `SecretId`/`SecretKey` will not work).
- `firecrawl`: self-hosted instances need no key; run `veri config set providers.firecrawl.base_url <url>`.
- `xai`, `openai`, `anthropic`: opt-in `ask` providers only (do not enable `veri search` / `veri fetch`); also support compatible relays via `base_url`, `auth_header`, and `custom_headers`.
- `github` (optional, fetch only): run `veri key set github` only to raise GitHub API limits or read private repos via `veri fetch` (https://github.com/settings/tokens).

> Need more configuration or provider details? See https://github.com/maybk/veri/blob/main/docs/en/guide/usage.md and https://github.com/maybk/veri/blob/main/docs/en/guide/configuration.md
