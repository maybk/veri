#!/bin/sh
# veri official uninstaller for macOS and Linux (POSIX sh).
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/maybk/veri/main/scripts/uninstall.sh | sh
#   curl -fsSL https://raw.githubusercontent.com/maybk/veri/main/scripts/uninstall.sh | sh -s -- --dry-run
#   curl -fsSL https://raw.githubusercontent.com/maybk/veri/main/scripts/uninstall.sh | sh -s -- --purge
#   curl -fsSL https://raw.githubusercontent.com/maybk/veri/main/scripts/uninstall.sh | sh -s -- --bin-dir "$HOME/bin"
#
# Environment variables:
#   VERI_INSTALL_DIR     Target directory containing the veri binary (default: $HOME/.local/bin)
#   VERI_PURGE           Set to 1/true/yes to also remove ~/.config/veri and ~/.cache/veri
#   VERI_DRY_RUN         Set to 1/true/yes to preview actions without modifying files

set -eu

REPO="maybk/veri"
BINARY="veri"
NPM_PACKAGE="@maybk/veri"

say() { printf '%s\n' "$*"; }
info() { printf '%s\n' "$*" >&2; }
die() {
  printf 'error: %s\n' "$*" >&2
  exit 1
}

trim_ws() {
  printf '%s' "${1:-}" | sed 's/^[[:space:]]*//;s/[[:space:]]*$//'
}

to_lower() {
  printf '%s' "$1" | LC_ALL=C tr 'A-Z' 'a-z'
}

is_truthy() {
  case "$(to_lower "$(trim_ws "${1:-}")")" in
    1 | true | yes | on) return 0 ;;
    *) return 1 ;;
  esac
}

BIN_DIR="$(trim_ws "${VERI_INSTALL_DIR:-}")"
EXPLICIT_BIN_DIR=0
if [ -n "$BIN_DIR" ]; then
  EXPLICIT_BIN_DIR=1
fi
PURGE=0
DRY_RUN=0

if is_truthy "${VERI_PURGE:-}"; then
  PURGE=1
fi
if is_truthy "${VERI_DRY_RUN:-}"; then
  DRY_RUN=1
fi

usage() {
  cat >&2 <<EOF
veri uninstaller (macOS / Linux)

Usage: uninstall.sh [options]

Options:
  --bin-dir <dir>   Directory containing the veri binary (default: \$HOME/.local/bin)
  --purge           Also remove local config, encrypted keys (~/.config/veri), and cache (~/.cache/veri)
  --dry-run         Show what would be removed without making changes
  -h, --help        Show this help message

Environment:
  VERI_INSTALL_DIR  Same as --bin-dir
  VERI_PURGE        Set to 1/true/yes for --purge
  VERI_DRY_RUN      Set to 1/true/yes for --dry-run
EOF
}

detect_os() {
  os_raw="$(uname -s 2>/dev/null || echo unknown)"
  case "$os_raw" in
    Linux | Darwin) ;;
    MINGW* | MSYS* | CYGWIN* | Windows_NT)
      die "Windows detected. Use PowerShell instead:
  irm https://raw.githubusercontent.com/${REPO}/main/scripts/uninstall.ps1 | iex"
      ;;
    *)
      die "unsupported operating system: $os_raw"
      ;;
  esac
}

normalize_dir() {
  d="$1"
  while [ "$d" != "/" ]; do
    case "$d" in
      */) d="${d%/}" ;;
      *) break ;;
    esac
  done
  printf '%s' "$d"
}

is_unsafe_root_dir() {
  raw_d="$(normalize_dir "$1")"
  case "$raw_d" in
    "" | "/" | "/." | "/..") return 0 ;;
  esac
  if [ -d "$raw_d" ]; then
    phys_d="$(CDPATH='' cd -P -- "$raw_d" >/dev/null 2>&1 && pwd -P || printf '%s' "$raw_d")"
    [ "$phys_d" = "/" ] && return 0
    log_d="$(CDPATH='' cd -L -- "$raw_d" >/dev/null 2>&1 && pwd -L || printf '%s' "$raw_d")"
    [ "$log_d" = "/" ] && return 0
  fi
  return 1
}

resolve_path() {
  target="$1"
  hops=0
  while [ -L "$target" ] && [ "$hops" -lt 16 ]; do
    link="$(readlink -- "$target" 2>/dev/null || true)"
    [ -n "$link" ] || break
    case "$link" in
      /*) target="$link" ;;
      *) target="$(dirname -- "$target")/$link" ;;
    esac
    hops=$((hops + 1))
  done

  dir="$(dirname -- "$target")"
  base="$(basename -- "$target")"
  if [ -d "$dir" ]; then
    abs_dir="$(CDPATH='' cd -P -- "$dir" >/dev/null 2>&1 && pwd -P || printf '%s' "$dir")"
    if [ "$abs_dir" = "/" ]; then
      printf '/%s' "$base"
    else
      printf '%s/%s' "$abs_dir" "$base"
    fi
  else
    printf '%s' "$target"
  fi
}

is_npm_path() {
  case "$1" in
    */node_modules/* | */.pnpm/* | */pnpm/global/* | */pnpm-global/* | */library/pnpm/* | */share/pnpm/* | */.bun/* | */bun/install/*) return 0 ;;
    *) return 1 ;;
  esac
}

has_pnpm_global_pkg() {
  parent_dir="$(dirname -- "$1")"
  [ -d "${parent_dir}/global" ] || return 1
  for ver_dir in "${parent_dir}/global"/*; do
    if [ -d "${ver_dir}/node_modules/${NPM_PACKAGE}" ]; then
      return 0
    fi
  done
  return 1
}

is_mise_runtime_tool() {
  case "$1" in
    bun | deno | go | node | nodejs | pnpm | python | rust | yarn) return 0 ;;
    *) return 1 ;;
  esac
}

mise_uninstall_cmd() {
  case "$1" in
    npm-maybk-veri) printf 'mise uninstall npm:%s' "$NPM_PACKAGE" ;;
    github-maybk-veri) printf 'mise uninstall github:%s' "$REPO" ;;
    ubi-maybk-veri) printf 'mise uninstall ubi:%s' "$REPO" ;;
    aqua-maybk-veri) printf 'mise uninstall aqua:%s' "$REPO" ;;
    *) printf 'mise uninstall %s' "$BINARY" ;;
  esac
}

# Mirrors internal/update/install_method.go precedence so package-manager-managed
# or system-managed binaries are never removed out from under their manager.
detect_managed_command() {
  raw_orig="$1"
  res_orig="$2"
  raw_lower="$(to_lower "$raw_orig")"
  res_lower="$(to_lower "$res_orig")"

  # 1. mise installs (excluding language runtime directories)
  mise_runtime=0
  for p in "$res_lower" "$raw_lower"; do
    case "$p" in
      */mise/installs/*/*)
        rest="${p#*/mise/installs/}"
        tool="${rest%%/*}"
        if [ -n "$tool" ]; then
          if is_mise_runtime_tool "$tool"; then
            mise_runtime=1
            break
          fi
          mise_uninstall_cmd "$tool"
          return 0
        fi
        ;;
    esac
  done
  if [ "$mise_runtime" -eq 0 ] && ! is_npm_path "$raw_lower" && ! is_npm_path "$res_lower"; then
    for p in "$raw_lower" "$res_lower"; do
      case "$p" in
        */mise/shims/*)
          printf 'mise uninstall %s' "$BINARY"
          return 0
          ;;
      esac
    done
  fi

  # 2. npm / pnpm / bun (including pnpm wrapper scripts in ~/Library/pnpm or ~/.local/share/pnpm)
  if is_npm_path "$raw_lower" || is_npm_path "$res_lower"; then
    for p in "$raw_lower" "$res_lower"; do
      case "$p" in
        */.pnpm/* | */pnpm/global/* | */pnpm-global/* | */library/pnpm/* | */share/pnpm/*)
          printf 'pnpm remove -g %s' "$NPM_PACKAGE"
          return 0
          ;;
        */.bun/* | */bun/install/*)
          printf 'bun remove -g %s' "$NPM_PACKAGE"
          return 0
          ;;
      esac
    done
    printf 'npm uninstall -g %s' "$NPM_PACKAGE"
    return 0
  fi
  if has_pnpm_global_pkg "$raw_orig" || has_pnpm_global_pkg "$res_orig"; then
    printf 'pnpm remove -g %s' "$NPM_PACKAGE"
    return 0
  fi

  # 3. Homebrew (macOS / Linux)
  for p in "$raw_lower" "$res_lower"; do
    case "$p" in
      /opt/homebrew/* | /usr/local/cellar/* | /home/linuxbrew/* | */.linuxbrew/* | */cellar/veri/*)
        printf 'brew uninstall %s' "$BINARY"
        return 0
        ;;
    esac
  done

  # 4. Read-only / OS package-manager system directories
  for p in "$raw_lower" "$res_lower"; do
    case "$p" in
      /usr/bin/* | /bin/* | /sbin/* | /usr/sbin/* | /snap/* | /nix/store/*)
        printf 'SYSTEM'
        return 0
        ;;
    esac
  done

  return 1
}

refuse_if_managed() {
  cand="$1"
  resolved="$(resolve_path "$cand")"
  managed="$(detect_managed_command "$cand" "$resolved" || true)"
  if [ "$managed" = "SYSTEM" ]; then
    die "${BINARY} at ${cand} is in a system-managed directory; remove it with your OS package manager."
  fi
  if [ -n "$managed" ]; then
    die "${BINARY} at ${cand} is managed by a package manager. Uninstall it with:
  ${managed}"
  fi
}

find_other_on_path() {
  skip_resolved="$1"
  rem="${PATH:-}"
  while [ -n "$rem" ]; do
    case "$rem" in
      *:*)
        entry="${rem%%:*}"
        rem="${rem#*:}"
        ;;
      *)
        entry="$rem"
        rem=""
        ;;
    esac
    [ -n "$entry" ] || entry="."
    cand="$(normalize_dir "$entry")/${BINARY}"
    if [ -x "$cand" ] && [ ! -d "$cand" ]; then
      cand_res="$(resolve_path "$cand")"
      if [ "$cand_res" != "$skip_resolved" ]; then
        printf '%s' "$cand"
        return 0
      fi
    fi
  done
  return 1
}

is_safe_veri_dir() {
  dir="$1"
  [ -n "$dir" ] || return 1
  [ -d "$dir" ] || return 1
  [ ! -L "$dir" ] || return 1
  [ "$(basename -- "$dir")" = "$BINARY" ] || return 1
  home_base="${HOME_TRIMMED%/}"
  case "$dir" in
    / | "$home_base" | "${home_base}/.config" | "${home_base}/.cache") return 1 ;;
  esac
  return 0
}

remove_file_entry() {
  path="$1"
  if [ "$DRY_RUN" -eq 1 ]; then
    say "[dry-run] Would remove ${path}"
    return 0
  fi
  rm -f -- "$path" || die "failed to remove ${path} (check directory permissions)"
  say "Removed ${path}"
}

remove_dir_entry() {
  dir="$1"
  label="$2"
  if [ -L "$dir" ]; then
    say "Skipping symlink for ${label}: ${dir}"
    return 0
  fi
  if ! is_safe_veri_dir "$dir"; then
    return 0
  fi
  if [ "$DRY_RUN" -eq 1 ]; then
    say "[dry-run] Would remove ${label}: ${dir}"
    return 0
  fi
  rm -rf -- "$dir" || die "failed to remove ${label}: ${dir}"
  say "Removed ${label}: ${dir}"
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --bin-dir)
      [ "$#" -ge 2 ] || die "--bin-dir requires a value"
      BIN_DIR="$(trim_ws "$2")"
      [ -n "$BIN_DIR" ] || die "--bin-dir must not be empty"
      EXPLICIT_BIN_DIR=1
      shift 2
      ;;
    --bin-dir=*)
      BIN_DIR="$(trim_ws "${1#*=}")"
      [ -n "$BIN_DIR" ] || die "--bin-dir must not be empty"
      EXPLICIT_BIN_DIR=1
      shift
      ;;
    --purge)
      PURGE=1
      shift
      ;;
    --dry-run)
      DRY_RUN=1
      shift
      ;;
    -h | --help)
      usage
      exit 0
      ;;
    *)
      usage
      die "unknown option: $1"
      ;;
  esac
done

detect_os

if [ "$EXPLICIT_BIN_DIR" -eq 1 ]; then
  if is_unsafe_root_dir "$BIN_DIR"; then
    die "refusing unsafe installation directory: ${BIN_DIR}"
  fi
  DEST="$(normalize_dir "$BIN_DIR")"
else
  [ -n "${HOME:-}" ] || die "HOME is not set; pass --bin-dir <dir>"
  DEST="$(normalize_dir "${HOME%/}/.local/bin")"
fi

TARGET="${DEST}/${BINARY}"
TARGET_RESOLVED="$(resolve_path "$TARGET")"
REMOVED_BIN=0

if [ -e "$TARGET" ] || [ -L "$TARGET" ]; then
  if [ -d "$TARGET" ] && [ ! -L "$TARGET" ]; then
    die "target ${TARGET} is a directory; refusing to remove"
  fi
  refuse_if_managed "$TARGET"
  remove_file_entry "$TARGET"
  REMOVED_BIN=1
elif [ "$EXPLICIT_BIN_DIR" -eq 0 ]; then
  on_path="$(command -v "$BINARY" 2>/dev/null || true)"
  if [ -n "$on_path" ]; then
    refuse_if_managed "$on_path"
    die "${BINARY} was not found at ${TARGET}, but another installation exists at ${on_path}.
Re-run with --bin-dir \"$(dirname -- "$on_path")\" to remove it."
  fi
  info "${BINARY} is not installed at ${TARGET}."
else
  info "${BINARY} is not installed at ${TARGET}."
fi

# Warn if another veri binary resolves on PATH (works accurately under --dry-run too).
other_on_path="$(find_other_on_path "$TARGET_RESOLVED" || true)"
if [ -n "$other_on_path" ]; then
  other_res="$(resolve_path "$other_on_path")"
  other_managed="$(detect_managed_command "$other_on_path" "$other_res" || true)"
  say ""
  if [ "$other_managed" = "SYSTEM" ]; then
    say "Note: another ${BINARY} binary remains on PATH at ${other_on_path} (system-managed)."
  elif [ -n "$other_managed" ]; then
    say "Note: another ${BINARY} binary remains on PATH at ${other_on_path} (remove with: ${other_managed})."
  else
    say "Note: another ${BINARY} binary remains on PATH at ${other_on_path}."
  fi
fi

HOME_TRIMMED=""
if [ -n "${HOME:-}" ]; then
  HOME_TRIMMED="$(normalize_dir "$HOME")"
fi
CONFIG_DIR=""
CACHE_DIR=""
SKILL_DIR=""
if [ -n "$HOME_TRIMMED" ] && [ "$HOME_TRIMMED" != "/" ]; then
  CONFIG_DIR="${HOME_TRIMMED}/.config/${BINARY}"
  CACHE_DIR="${HOME_TRIMMED}/.cache/${BINARY}"
  SKILL_DIR="${HOME_TRIMMED}/.agents/skills/${BINARY}"
fi

XDG_CONFIG_DIR=""
if [ -n "${XDG_CONFIG_HOME:-}" ]; then
  xdg_cfg_base="$(normalize_dir "$XDG_CONFIG_HOME")"
  if [ "$xdg_cfg_base" != "/" ] && [ "${xdg_cfg_base}/${BINARY}" != "$CONFIG_DIR" ]; then
    XDG_CONFIG_DIR="${xdg_cfg_base}/${BINARY}"
  fi
fi

XDG_CACHE_DIR=""
if [ -n "${XDG_CACHE_HOME:-}" ]; then
  xdg_cache_base="$(normalize_dir "$XDG_CACHE_HOME")"
  if [ "$xdg_cache_base" != "/" ] && [ "${xdg_cache_base}/${BINARY}" != "$CACHE_DIR" ]; then
    XDG_CACHE_DIR="${xdg_cache_base}/${BINARY}"
  fi
fi

if [ "$PURGE" -eq 1 ]; then
  if [ -n "$CACHE_DIR" ] && { [ -e "$CACHE_DIR" ] || [ -L "$CACHE_DIR" ]; }; then
    remove_dir_entry "$CACHE_DIR" "cache directory"
  fi
  if [ -n "$CONFIG_DIR" ] && { [ -e "$CONFIG_DIR" ] || [ -L "$CONFIG_DIR" ]; }; then
    remove_dir_entry "$CONFIG_DIR" "config & credentials directory"
  fi

  has_custom=0
  [ -n "${VERI_CONFIG:-}" ] && has_custom=1
  [ -n "${VERI_SECRETS_DIR:-}" ] && has_custom=1
  [ -n "${VERI_CACHE_DIR:-}" ] && has_custom=1
  if [ -n "$XDG_CONFIG_DIR" ] && [ -e "$XDG_CONFIG_DIR" ]; then
    has_custom=1
  fi
  if [ -n "$XDG_CACHE_DIR" ] && [ -e "$XDG_CACHE_DIR" ]; then
    has_custom=1
  fi
  if [ "$has_custom" -eq 1 ]; then
    say ""
    say "Custom environment paths were not removed automatically:"
    if [ -n "${VERI_CONFIG:-}" ]; then say "  - VERI_CONFIG: ${VERI_CONFIG}"; fi
    if [ -n "${VERI_SECRETS_DIR:-}" ]; then say "  - VERI_SECRETS_DIR: ${VERI_SECRETS_DIR}"; fi
    if [ -n "${VERI_CACHE_DIR:-}" ]; then say "  - VERI_CACHE_DIR: ${VERI_CACHE_DIR}"; fi
    if [ -n "$XDG_CONFIG_DIR" ] && [ -e "$XDG_CONFIG_DIR" ]; then say "  - XDG_CONFIG_HOME: ${XDG_CONFIG_DIR}"; fi
    if [ -n "$XDG_CACHE_DIR" ] && [ -e "$XDG_CACHE_DIR" ]; then say "  - XDG_CACHE_HOME: ${XDG_CACHE_DIR}"; fi
  fi
else
  has_kept=0
  if [ -n "$CONFIG_DIR" ] && [ -e "$CONFIG_DIR" ]; then has_kept=1; fi
  if [ -n "$CACHE_DIR" ] && [ -e "$CACHE_DIR" ]; then has_kept=1; fi
  if [ -n "$XDG_CONFIG_DIR" ] && [ -e "$XDG_CONFIG_DIR" ]; then has_kept=1; fi
  if [ -n "$XDG_CACHE_DIR" ] && [ -e "$XDG_CACHE_DIR" ]; then has_kept=1; fi
  if [ "$has_kept" -eq 1 ]; then
    say ""
    say "Kept local data (pass --purge to remove default directories):"
    if [ -n "$CONFIG_DIR" ] && [ -e "$CONFIG_DIR" ]; then say "  - Config & encrypted keys: ${CONFIG_DIR}"; fi
    if [ -n "$CACHE_DIR" ] && [ -e "$CACHE_DIR" ]; then say "  - Local disk cache:        ${CACHE_DIR}"; fi
    if [ -n "$XDG_CONFIG_DIR" ] && [ -e "$XDG_CONFIG_DIR" ]; then say "  - XDG config directory:    ${XDG_CONFIG_DIR}"; fi
    if [ -n "$XDG_CACHE_DIR" ] && [ -e "$XDG_CACHE_DIR" ]; then say "  - XDG cache directory:     ${XDG_CACHE_DIR}"; fi
  fi
fi

if [ -n "$SKILL_DIR" ] && [ -e "$SKILL_DIR" ]; then
  say ""
  say "Optional Agent Skill still present at ${SKILL_DIR}:"
  say "  npx skills remove ${BINARY} -g   (or: rm -rf \"${SKILL_DIR}\")"
fi

if [ "$REMOVED_BIN" -eq 1 ] || [ "$PURGE" -eq 1 ]; then
  say ""
  say "If you registered veri in an MCP client, remove the \"${BINARY}\" entry from its mcpServers config."
fi
