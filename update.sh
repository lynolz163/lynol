#!/usr/bin/env bash
# lynol 更新脚本：① Docker 更新（拉新镜像重建）  ② 本地编译更新（重建二进制）
# 与 install.sh 对应：install 负责首次落地，update 负责升级到新版本。
# DB 迁移无需手动执行——lynol 每次启动都会幂等重跑 schema.sql（含 ADD COLUMN/CREATE
# INDEX IF NOT EXISTS），所以“重启即迁移”。数据（pgdata 卷、./data、./skills）不受影响。
set -euo pipefail
cd "$(cd "$(dirname "$0")" && pwd)"

info(){ printf '\033[36m[*]\033[0m %s\n' "$*"; }
ok(){   printf '\033[32m[+]\033[0m %s\n' "$*"; }
warn(){ printf '\033[33m[!]\033[0m %s\n' "$*"; }
die(){  printf '\033[31m[x]\033[0m %s\n' "$*" >&2; exit 1; }
ask(){  local p="$1" d="${2:-}" a; read -rp "$p${d:+ [$d]}: " a; echo "${a:-$d}"; }

# ── 可选：同步仓库到最新代码（compose/脚本/本地编译源码都靠它更新）───────
sync_repo(){
  [ -e .git ] && command -v git >/dev/null 2>&1 || { warn "非 git 工作副本，跳过 git pull"; return; }
  [ "$(ask '从 lynolz163/lynol 的 main 拉取最新代码? (y/n)' y)" = y ] || return 0
  git pull --ff-only https://github.com/lynolz163/lynol.git main || die "同步 lynolz163/lynol 失败，升级已停止。请检查网络和本地分支后重试。"
}

# ── ① Docker 更新 ───────────────────────────────
update_docker(){
  command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1 \
    || die "未检测到 docker / docker compose，请先用 ./install.sh 安装部署"
  [ -f .env ] || die "未找到 .env，请先运行 ./install.sh 完成首次部署"

  # 可选：升级到指定版本 tag（不填则沿用 .env 中的 LYNOL_TAG，缺省为 latest）
  local tag; tag="$(ask '目标镜像 tag（回车沿用 .env / latest）' '')"
  if [ -n "$tag" ]; then
    if grep -q '^LYNOL_TAG=' .env; then
      sed -i.bak "s|^LYNOL_TAG=.*|LYNOL_TAG=${tag}|" .env && rm -f .env.bak
    else
      printf '\nLYNOL_TAG=%s\n' "$tag" >> .env
    fi
    ok "已将 LYNOL_TAG 设为 ${tag}"
  fi

  # 只动 lynol：postgres 是固定的 16-alpine，不需要跟着升级（拉它纯属浪费带宽，
  # 且大版本变动还会有兼容风险）。lynol 声明了 depends_on postgres，所以带服务名
  # up 时若 pg 没起会自动拉起，已在跑的则原样保留、不重建。
  info "拉取新镜像（仅 lynol）…"
  docker compose pull lynol
  info "重建并启动（lynol 重启时自动迁移 schema）…"
  docker compose up -d lynol
  ok "更新完成 → http://localhost:8787"
  info "查看日志：docker compose logs -f lynol"
  info "清理旧镜像（可选）：docker image prune -f"
}

# ── ② 本地编译更新 ──────────────────────────────
update_local(){
  [ -f config.json ] || warn "未找到 config.json——若首次部署请改用 ./install.sh"
  ./build.sh --local
  info "请停止当前服务并通过 ./start.sh 启动新版本"
}

echo "=============================="
echo "  lynol 更新"
echo "  1) Docker 更新（拉新镜像重建）"
echo "  2) 本地更新（go 重新编译）"
echo "=============================="
case "$(ask '选择' 1)" in
  1) sync_repo; update_docker ;;
  2) sync_repo; update_local ;;
  *) die "无效选择" ;;
esac
