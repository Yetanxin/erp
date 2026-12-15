#!/usr/bin/env bash
# =============================================================
# Linux 一键启动（systemd 部署环境）：同时管理业务端与管理端两个服务
#
# 用法：
#   ./start-linux.sh             启动（已运行则跳过）
#   ./start-linux.sh --restart   重启
#   ./start-linux.sh --status    只看状态（两个服务 + 健康检查）
#   ./start-linux.sh --stop      停止
#   ./start-linux.sh --no-open   不尝试打开浏览器（服务器上默认就打不开）
#
# 前提：已按 deploy/README.md 完成部署：
#   - 业务端 erp.service        -> /usr/local/bin/erp-server  :8080
#   - 管理端 erp-admin.service  -> /usr/local/bin/erp-admin   :8081
#   - 环境文件 /etc/erp/erp.env（PORT / ADMIN_PORT / DB_DSN / SYS_DSN）
# =============================================================
set -uo pipefail

SERVICE_BIZ="erp"
SERVICE_ADMIN="erp-admin"
ENV_FILE="/etc/erp/erp.env"

ACTION="start"
OPEN_BROWSER=1
for arg in "$@"; do
  case "$arg" in
    --restart)   ACTION="restart" ;;
    --stop)      ACTION="stop" ;;
    --status)    ACTION="status" ;;
    --no-open)   OPEN_BROWSER=0 ;;
    -h|--help)
      sed -n '2,18p' "$0" | sed 's/^# \{0,1\}//'
      exit 0 ;;
    *) echo "未知参数：$arg（用 --help 查看用法）"; exit 1 ;;
  esac
done

# 需要时自动加 sudo
SUDO=""
if [ "$(id -u)" -ne 0 ]; then
  if command -v sudo >/dev/null 2>&1; then SUDO="sudo"; else
    echo "请用 root 运行，或先安装 sudo"; exit 1
  fi
fi

PORT=$(grep -E '^[[:space:]]*PORT[[:space:]]*=' "$ENV_FILE" 2>/dev/null | head -1 | cut -d= -f2 | tr -d '[:space:]')
PORT=${PORT:-8080}
ADMIN_PORT=$(grep -E '^[[:space:]]*ADMIN_PORT[[:space:]]*=' "$ENV_FILE" 2>/dev/null | head -1 | cut -d= -f2 | tr -d '[:space:]')
ADMIN_PORT=${ADMIN_PORT:-8081}

health_biz()   { curl -fsS -m 2 "http://127.0.0.1:${PORT}/healthz" >/dev/null 2>&1; }
health_admin() { curl -fsS -m 2 "http://127.0.0.1:${ADMIN_PORT}/healthz" >/dev/null 2>&1; }

print_urls() {
  local ip
  ip=$(hostname -I 2>/dev/null | awk '{print $1}')
  echo ""
  echo "  业务端   : http://127.0.0.1:${PORT}/   (账套 + 操作员账号，如 admin / admin123)"
  echo "  管理端   : http://127.0.0.1:${ADMIN_PORT}/   (系统管理员 sysadmin / sys123456)"
  [ -n "${ip:-}" ] && echo "  局域网   : http://${ip}:${PORT}/  |  http://${ip}:${ADMIN_PORT}/"
  echo "  日志     : journalctl -u ${SERVICE_BIZ} -f  /  journalctl -u ${SERVICE_ADMIN} -f"
  echo "  停止服务 : $0 --stop"
  echo ""
}

show_status() {
  $SUDO systemctl status "$SERVICE_BIZ" "$SERVICE_ADMIN" --no-pager || true
  health_biz   && echo "业务端健康检查: ok" || echo "业务端健康检查: 失败（8080 未就绪或数据库不可用）"
  health_admin && echo "管理端健康检查: ok" || echo "管理端健康检查: 失败（8081 未就绪或系统库不可用）"
  print_urls
}

case "$ACTION" in
  status)
    show_status
    exit 0
    ;;
  stop)
    $SUDO systemctl stop "$SERVICE_BIZ" "$SERVICE_ADMIN"
    echo "已停止 ${SERVICE_BIZ} / ${SERVICE_ADMIN}"
    exit 0
    ;;
  restart)
    echo "重启 ${SERVICE_BIZ} / ${SERVICE_ADMIN} ..."
    $SUDO systemctl restart "$SERVICE_BIZ" "$SERVICE_ADMIN"
    ;;
  start)
    if health_biz && health_admin; then
      echo "两个服务已在运行，跳过启动"
      print_urls
      [ "$OPEN_BROWSER" -eq 1 ] && command -v xdg-open >/dev/null 2>&1 && [ -n "${DISPLAY:-}" ] \
        && xdg-open "http://127.0.0.1:${PORT}/" >/dev/null 2>&1 &
      exit 0
    fi
    echo "启动 ${SERVICE_BIZ} / ${SERVICE_ADMIN} ..."
    $SUDO systemctl start "$SERVICE_BIZ" "$SERVICE_ADMIN"
    ;;
esac

# 等两个服务都通过探活（最多 20 秒）
for i in $(seq 1 40); do
  if health_biz && health_admin; then
    echo "启动成功（两个服务健康检查通过）"
    print_urls
    if [ "$OPEN_BROWSER" -eq 1 ] && command -v xdg-open >/dev/null 2>&1 && [ -n "${DISPLAY:-}" ]; then
      xdg-open "http://127.0.0.1:${PORT}/" >/dev/null 2>&1 &
    fi
    exit 0
  fi
  sleep 0.5
done

echo "启动失败：20 秒内未全部通过健康检查"
echo "--- 服务状态 ---"
$SUDO systemctl status "$SERVICE_BIZ" "$SERVICE_ADMIN" --no-pager || true
echo "--- 最近日志（业务端）---"
$SUDO journalctl -u "$SERVICE_BIZ" -n 15 --no-pager || true
echo "--- 最近日志（管理端）---"
$SUDO journalctl -u "$SERVICE_ADMIN" -n 15 --no-pager || true
exit 1
