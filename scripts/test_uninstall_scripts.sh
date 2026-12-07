#!/usr/bin/env bash
set -euo pipefail

# Isolate test execution from host environment overrides so tests never touch real user installs.
unset VERI_INSTALL_DIR VERI_PURGE VERI_DRY_RUN VERI_CONFIG VERI_SECRETS_DIR VERI_CACHE_DIR XDG_CONFIG_HOME XDG_CACHE_HOME CDPATH

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
uninstall_sh="$repo_root/scripts/uninstall.sh"
uninstall_ps1="$repo_root/scripts/uninstall.ps1"

test -s "$uninstall_sh"
test -s "$uninstall_ps1"

# 1. POSIX sh 语法与静态安全契约检查
sh -n "$uninstall_sh"
if command -v dash >/dev/null 2>&1; then
  dash -n "$uninstall_sh"
fi
grep -Fq "set -eu" "$uninstall_sh"
grep -Fq '.local/bin' "$uninstall_sh"
grep -Fq -- "--dry-run" "$uninstall_sh"
grep -Fq -- "--purge" "$uninstall_sh"
grep -Fq "brew uninstall" "$uninstall_sh"
grep -Fq "npm uninstall -g" "$uninstall_sh"
grep -Fq "pnpm remove -g" "$uninstall_sh"
grep -Fq "mise uninstall" "$uninstall_sh"

# 2. PowerShell 卸载脚本静态安全契约检查（若宿主安装 pwsh 则同步验证语法解析）
grep -Fq 'Set-StrictMode -Version Latest' "$uninstall_ps1"
grep -Fq 'DoNotExpandEnvironmentNames' "$uninstall_ps1"
grep -Fq 'RegistryValueKind' "$uninstall_ps1"
grep -Fq 'ReparsePoint' "$uninstall_ps1"
grep -Fq 'Remove-DirectoryNoFollow' "$uninstall_ps1"
grep -Fq '%LOCALAPPDATA%\veri\cache' "$uninstall_ps1"
grep -Fq 'Join-Path $DefaultRootDir "cache"' "$uninstall_ps1"
if grep -Fq '%USERPROFILE%\.cache\veri' "$uninstall_ps1"; then
  echo "uninstall.ps1 must use %LOCALAPPDATA%\\veri\\cache instead of legacy %USERPROFILE%\\.cache\\veri" >&2
  exit 1
fi
grep -Fq 'scoop uninstall' "$uninstall_ps1"
grep -Fq 'winget uninstall' "$uninstall_ps1"
grep -Fq 'npm uninstall -g' "$uninstall_ps1"
grep -Fq 'pnpm remove -g' "$uninstall_ps1"
grep -Fq 'mise uninstall' "$uninstall_ps1"
grep -Fq 'veri.exe' "$uninstall_ps1"
if grep -Fq "http://" "$uninstall_ps1"; then
  echo "uninstall.ps1 must not hardcode insecure http:// URLs" >&2
  exit 1
fi
if command -v pwsh >/dev/null 2>&1; then
  VERI_TEST_UNINSTALL_PS1="$uninstall_ps1" pwsh -NoProfile -Command '
    $tokens = $null
    $errors = $null
    [void][System.Management.Automation.Language.Parser]::ParseFile((Resolve-Path $env:VERI_TEST_UNINSTALL_PS1).Path, [ref]$tokens, [ref]$errors)
    if ($errors.Count -gt 0) {
      $errors | ForEach-Object { Write-Error $_.Message }
      exit 1
    }
  '
fi

# 3. 非法参数与危险路径拦截校验
sh "$uninstall_sh" --help >/dev/null 2>&1
for bad_dir in "" "   " "/" "///" "/." "/tmp/.."; do
  if sh "$uninstall_sh" --bin-dir "$bad_dir" >/dev/null 2>&1; then
    echo "uninstall.sh must reject unsafe --bin-dir: '$bad_dir'" >&2
    exit 1
  fi
done
if sh "$uninstall_sh" --unknown-flag >/dev/null 2>&1; then
  echo "uninstall.sh must reject unknown flags" >&2
  exit 1
fi
if env -u HOME PATH="/usr/bin:/bin" sh "$uninstall_sh" >/dev/null 2>&1; then
  echo "uninstall.sh must fail clearly when HOME is unset without --bin-dir" >&2
  exit 1
fi

# 4. Unix 宿主机端到端离线卸载测试（完全隔离在临时 HOME 与干净 PATH 中）
uname_s="$(uname -s 2>/dev/null || echo unknown)"
if [ "$uname_s" != "Linux" ] && [ "$uname_s" != "Darwin" ]; then
  exit 0
fi

tmp_dir="$(mktemp -d)"
cleanup() {
  rm -rf "$tmp_dir"
}
trap cleanup EXIT

safe_path="/usr/bin:/bin"
make_fake_veri() {
  local target="$1"
  mkdir -p "$(dirname "$target")"
  cat > "$target" <<'EOF'
#!/bin/sh
echo "veri mock"
EOF
  chmod 755 "$target"
}

run_uninstall_case() {
  local shell_bin="$1"
  local fake_home="$tmp_dir/home-${shell_bin##*/}"
  local bin_dir="$fake_home/.local/bin"
  mkdir -p "$fake_home/.config/veri/secrets" "$fake_home/.cache/veri/v1" "$fake_home/.agents/skills/veri"
  make_fake_veri "$bin_dir/veri"
  printf 'secret\n' > "$fake_home/.config/veri/secrets/secrets.json"
  printf 'Signature: 8a477f597d28d172789f06886806bc55\n' > "$fake_home/.cache/veri/CACHEDIR.TAG"
  printf 'cached\n' > "$fake_home/.cache/veri/v1/page.json"
  printf '# skill\n' > "$fake_home/.agents/skills/veri/SKILL.md"

  # 4a. --dry-run 仅预览，不删除任何文件
  dry_out="$(HOME="$fake_home" PATH="$bin_dir:$safe_path" "$shell_bin" "$uninstall_sh" --dry-run)"
  test -f "$bin_dir/veri"
  test -f "$fake_home/.config/veri/secrets/secrets.json"
  test -f "$fake_home/.cache/veri/CACHEDIR.TAG"
  test -f "$fake_home/.cache/veri/v1/page.json"
  test -f "$fake_home/.agents/skills/veri/SKILL.md"
  grep -Fq "[dry-run] Would remove $bin_dir/veri" <<<"$dry_out"
  grep -Fq "Kept local data" <<<"$dry_out"

  # 4b. 默认卸载仅移除二进制，保留配置、缓存与 Agent Skill 并给出提示
  def_out="$(HOME="$fake_home" PATH="$bin_dir:$safe_path" "$shell_bin" "$uninstall_sh")"
  test ! -e "$bin_dir/veri"
  test -f "$fake_home/.config/veri/secrets/secrets.json"
  test -f "$fake_home/.cache/veri/CACHEDIR.TAG"
  test -f "$fake_home/.cache/veri/v1/page.json"
  test -f "$fake_home/.agents/skills/veri/SKILL.md"
  grep -Fq "Removed $bin_dir/veri" <<<"$def_out"
  grep -Fq "$fake_home/.config/veri" <<<"$def_out"
  grep -Fq "$fake_home/.cache/veri" <<<"$def_out"
  grep -Fq "npx skills remove veri -g" <<<"$def_out"
  grep -Fq "mcpServers" <<<"$def_out"

  # 4c. 幂等重跑：二进制已不存在且 PATH 无其他实例时干净退出 0
  HOME="$fake_home" PATH="$bin_dir:$safe_path" "$shell_bin" "$uninstall_sh" >/dev/null 2>&1

  # 4d. --purge --dry-run（含环境变量 VERI_DRY_RUN / VERI_PURGE）仅预览，不删除配置/缓存
  purge_dry="$(HOME="$fake_home" PATH="$bin_dir:$safe_path" VERI_DRY_RUN=" 1 " VERI_PURGE=" true " "$shell_bin" "$uninstall_sh" 2>&1)"
  test -d "$fake_home/.config/veri"
  test -d "$fake_home/.cache/veri"
  grep -Fq "[dry-run] Would remove cache directory: $fake_home/.cache/veri" <<<"$purge_dry"
  grep -Fq "[dry-run] Would remove config & credentials directory: $fake_home/.config/veri" <<<"$purge_dry"

  # 4e. --purge 删除默认配置与缓存，但不删自定义 VERI_CONFIG / XDG_CONFIG_HOME 与 Skill
  custom_cfg="$tmp_dir/custom-config-${shell_bin##*/}.toml"
  xdg_cfg="$tmp_dir/xdg-cfg-${shell_bin##*/}"
  mkdir -p "$xdg_cfg/veri"
  printf 'custom\n' > "$custom_cfg"
  printf 'xdg\n' > "$xdg_cfg/veri/config.toml"
  purge_out="$(HOME="$fake_home" PATH="$bin_dir:$safe_path" VERI_CONFIG="$custom_cfg" XDG_CONFIG_HOME="$xdg_cfg" "$shell_bin" "$uninstall_sh" --purge 2>&1)"
  test ! -e "$fake_home/.config/veri"
  test ! -e "$fake_home/.cache/veri"
  test -f "$custom_cfg"
  test -f "$xdg_cfg/veri/config.toml"
  test -f "$fake_home/.agents/skills/veri/SKILL.md"
  grep -Fq "Custom environment paths were not removed automatically:" <<<"$purge_out"
  grep -Fq "$custom_cfg" <<<"$purge_out"
  grep -Fq "$xdg_cfg/veri" <<<"$purge_out"
}

run_uninstall_case "/bin/sh"
if command -v dash >/dev/null 2>&1; then
  run_uninstall_case "$(command -v dash)"
fi

# 5. 符号链接防误删守卫：~/.config/veri 为指向外部目录的软链接时 --purge 不得删除目标目录
sym_home="$tmp_dir/sym-home"
precious_dir="$tmp_dir/precious-dotfiles"
mkdir -p "$sym_home/.config" "$precious_dir"
printf 'keep-me\n' > "$precious_dir/important.txt"
ln -s "$precious_dir" "$sym_home/.config/veri"
sym_out="$(HOME="$sym_home" PATH="$safe_path" sh "$uninstall_sh" --purge 2>&1)"
test -L "$sym_home/.config/veri"
test -f "$precious_dir/important.txt"
grep -Fq "Skipping symlink for config & credentials directory" <<<"$sym_out"

# 6. 自定义 --bin-dir（含尾部斜杠、空格、前导连字符、未设 HOME 及设置 CDPATH）
custom_home="$tmp_dir/custom-home"
custom_bin="$tmp_dir/custom bin"
dash_dir="$tmp_dir/-leading-dash"
mkdir -p "$custom_home" "$custom_bin" "$dash_dir"
make_fake_veri "$custom_bin/veri"
printf 'sibling\n' > "$custom_bin/other-tool"
env -u HOME CDPATH="$tmp_dir" PATH="$safe_path" sh "$uninstall_sh" --bin-dir "$custom_bin/" >/dev/null
test ! -e "$custom_bin/veri"
test -f "$custom_bin/other-tool"

make_fake_veri "$dash_dir/veri"
(cd "$tmp_dir" && HOME="$custom_home" CDPATH="$tmp_dir" PATH="$safe_path" sh "$uninstall_sh" --bin-dir "-leading-dash" >/dev/null)
test ! -e "$dash_dir/veri"

# 7. 默认路径缺失但 PATH 上存在自定义独立二进制时，拒绝盲删并提示 --bin-dir
alt_home="$tmp_dir/alt-home"
alt_bin="$tmp_dir/alt-bin"
mkdir -p "$alt_home" "$alt_bin"
make_fake_veri "$alt_bin/veri"
if alt_err="$(HOME="$alt_home" PATH="$alt_bin:$safe_path" sh "$uninstall_sh" 2>&1)"; then
  echo "uninstall.sh must not silently delete non-default PATH binary without --bin-dir" >&2
  exit 1
fi
test -f "$alt_bin/veri"
grep -Fq -- "--bin-dir \"$alt_bin\"" <<<"$alt_err"

# 8. 目录目标防护：若目标路径为目录则拒绝删除
dir_home="$tmp_dir/dir-home"
mkdir -p "$dir_home/.local/bin/veri"
if HOME="$dir_home" PATH="$safe_path" sh "$uninstall_sh" >/dev/null 2>&1; then
  echo "uninstall.sh must refuse when target path is a directory" >&2
  exit 1
fi
test -d "$dir_home/.local/bin/veri"

# 9. 包管理器托管目录（含符号链接链与 pnpm wrapper）拒绝直接删除并输出准确卸载命令
assert_managed_refused() {
  local label="$1"
  local fake_bin="$2"
  local expected_cmd="$3"
  local mgr_home="$tmp_dir/mgr-home-$label"
  local mgr_dir
  mgr_dir="$(dirname "$fake_bin")"
  mkdir -p "$mgr_home"
  if [ ! -e "$fake_bin" ] && [ ! -L "$fake_bin" ]; then
    make_fake_veri "$fake_bin"
  fi

  local err_out
  if err_out="$(HOME="$mgr_home" PATH="$mgr_dir:$safe_path" sh "$uninstall_sh" 2>&1)"; then
    echo "uninstall.sh must refuse $label install on PATH ($fake_bin)" >&2
    exit 1
  fi
  test -e "$fake_bin" || test -L "$fake_bin"
  grep -Fq "$expected_cmd" <<<"$err_out"

  if err_out="$(HOME="$mgr_home" PATH="$safe_path" sh "$uninstall_sh" --bin-dir "$mgr_dir" 2>&1)"; then
    echo "uninstall.sh must refuse $label install via --bin-dir ($fake_bin)" >&2
    exit 1
  fi
  test -e "$fake_bin" || test -L "$fake_bin"
  grep -Fq "$expected_cmd" <<<"$err_out"
}

assert_managed_refused "homebrew" "$tmp_dir/brew/Cellar/veri/0.3.0/bin/veri" "brew uninstall veri"
assert_managed_refused "npm" "$tmp_dir/npm/lib/node_modules/@maybk/veri/bin/veri" "npm uninstall -g @maybk/veri"
assert_managed_refused "pnpm-store" "$tmp_dir/pnpm/global/5/node_modules/@maybk/veri/bin/veri" "pnpm remove -g @maybk/veri"
assert_managed_refused "pnpm-macos-shim" "$tmp_dir/Library/pnpm/veri" "pnpm remove -g @maybk/veri"
assert_managed_refused "pnpm-linux-shim" "$tmp_dir/.local/share/pnpm/veri" "pnpm remove -g @maybk/veri"
assert_managed_refused "bun" "$tmp_dir/home/.bun/install/global/node_modules/@maybk/veri/bin/veri" "bun remove -g @maybk/veri"
assert_managed_refused "mise-github" "$tmp_dir/mise/installs/github-maybk-veri/0.3.0/bin/veri" "mise uninstall github:maybk/veri"
assert_managed_refused "mise-npm" "$tmp_dir/mise/installs/npm-maybk-veri/0.3.0/bin/veri" "mise uninstall npm:@maybk/veri"
assert_managed_refused "mise-node-npm" "$tmp_dir/mise/installs/node/22.0.0/lib/node_modules/@maybk/veri/bin/veri" "npm uninstall -g @maybk/veri"

# 9b. 相对符号链接解析校验（如 Homebrew /usr/local/bin/veri -> ../Cellar/veri/0.3.0/bin/veri）
mkdir -p "$tmp_dir/relbrew/bin"
make_fake_veri "$tmp_dir/relbrew/Cellar/veri/0.3.0/bin/veri"
ln -s "../Cellar/veri/0.3.0/bin/veri" "$tmp_dir/relbrew/bin/veri"
assert_managed_refused "homebrew-rel-symlink" "$tmp_dir/relbrew/bin/veri" "brew uninstall veri"

# 9c. 系统只读目录符号链接拒绝校验（指向 /bin/sh 模拟系统托管目录）
mkdir -p "$tmp_dir/syslink-bin"
ln -s "/bin/sh" "$tmp_dir/syslink-bin/veri"
assert_managed_refused "system-symlink" "$tmp_dir/syslink-bin/veri" "system-managed directory"

# 9d. mise shims 指向语言运行时（非 veri 工具目录）时不得误报 mise uninstall veri
mkdir -p "$tmp_dir/mise-go/mise/shims"
make_fake_veri "$tmp_dir/mise-go/mise/installs/go/1.27.0/bin/veri"
ln -s "../installs/go/1.27.0/bin/veri" "$tmp_dir/mise-go/mise/shims/veri"
mise_go_home="$tmp_dir/mise-go-home"
mkdir -p "$mise_go_home"
if mise_go_err="$(HOME="$mise_go_home" PATH="$tmp_dir/mise-go/mise/shims:$safe_path" sh "$uninstall_sh" 2>&1)"; then
  echo "uninstall.sh must not silently delete custom mise-go PATH binary without --bin-dir" >&2
  exit 1
fi
if grep -Fq "mise uninstall" <<<"$mise_go_err"; then
  echo "uninstall.sh must not misclassify mise runtime go shim as mise-managed veri: $mise_go_err" >&2
  exit 1
fi

# 10. 双份并存安装提示：--dry-run 与实际移除均能提示 PATH 上残留的 Homebrew 版本
dual_home="$tmp_dir/dual-home"
dual_brew_bin="$tmp_dir/dual-brew/Cellar/veri/0.3.0/bin"
mkdir -p "$dual_home/.local/bin" "$dual_brew_bin"
make_fake_veri "$dual_home/.local/bin/veri"
make_fake_veri "$dual_brew_bin/veri"
dual_dry="$(HOME="$dual_home" PATH="$dual_home/.local/bin:$dual_brew_bin:$safe_path" sh "$uninstall_sh" --dry-run)"
grep -Fq "another veri binary remains on PATH" <<<"$dual_dry"
grep -Fq "brew uninstall veri" <<<"$dual_dry"
dual_out="$(HOME="$dual_home" PATH="$dual_home/.local/bin:$dual_brew_bin:$safe_path" sh "$uninstall_sh")"
test ! -e "$dual_home/.local/bin/veri"
test -f "$dual_brew_bin/veri"
grep -Fq "another veri binary remains on PATH" <<<"$dual_out"
grep -Fq "brew uninstall veri" <<<"$dual_out"
