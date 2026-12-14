#!/usr/bin/env bash
# =============================================================
# Linux 一键启动（systemd 部署环境）：启动服务 -> 等探活 -> 打印访问地址
#
# 用法：
#   ./start-linux.sh             启动（已在运行则跳过）
#   ./start-linux.sh --restart   重启
#   ./start-linux.sh --status    只看状态
#   ./start-linux.sh --stop      停止
#   ./start-linux.sh --no-open   不尝试打开浏览器（服务器上默认就打不开）
#
# 前提：已按 deploy/README.md 完成部署（服务名 erp、配置 /etc/erp/erp.env）
# =============================================================
set -uo pipefail

SERVICE="erp"
ENV_FILE="/etc/erp/erp.env"
BIN="/usr/local/bin/erp-server"

ACTION="start"
OPEN_BROWSER=1
for arg in "$@"; do
  case "$arg" in
    --restart)   ACTION="restart" ;;
    --stop)      ACTION="stop" ;;
    --status)    ACTION="status" ;;
    --no-open)   OPEN_BROWSER=0 ;;
    -h|--help)
      sed -n '2,14p' "$0" | sed 's/^# \{0,1\}//'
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

health() {
  curl -fsS -m 2 "http://127.0.0.1:${PORT}/healthz" >/dev/null 2>&1
}

print_urls() {
  local ip
  ip=$(hostname -I 2>/dev/null | awk '{print $1}')
  echo ""
  echo "  本机地址 : http://127.0.0.1:${PORT}/"
  [ -n "${ip:-}" ] && echo "  局域网   : http://${ip}:${PORT}/"
  echo "  演示账号 : admin / admin123"
  echo "  查看日志 : journalctl -u ${SERVICE} -f"
  echo "  停止服务 : $0 --stop"
  echo ""
}

case "$ACTION" in
  status)
    $SUDO systemctl status "$SERVICE" --no-pager || true
    health && echo "健康检查: ok" || echo "健康检查: 失败（服务未就绪或数据库不可用）"
    print_urls
    exit 0
    ;;
  stop)
    $SUDO systemctl stop "$SERVICE"
    echo "已停止 ${SERVICE}"
    exit 0
    ;;
  restart)
    echo "重启 ${SERVICE} ..."
    $SUDO systemctl restart "$SERVICE"
    ;;
  start)
    if health; then
      echo "服务已在运行，跳过启动"
      print_urls
      [ "$OPEN_BROWSER" -eq 1 ] && command -v xdg-open >/dev/null 2>&1 && xdg-open "http://127.0.0.1:${PORT}/" >/dev/null 2>&1 &
      exit 0
    fi
    echo "启动 ${SERVICE} ..."
    $SUDO systemctl start "$SERVICE"
    ;;
esac

# 等探活（最多 20 秒）
for i in $(seq 1 40); do
  if health; then
    echo "启动成功（健康检查通过）"
    print_urls
    if [ "$OPEN_BROWSER" -eq 1 ] && command -v xdg-open >/dev/null 2>&1 && [ -n "${DISPLAY:-}" ]; then
      xdg-open "http://127.0.0.1:${PORT}/" >/dev/null 2>&1 &
    fi
    exit 0
  fi
  sleep 0.5
done

echo "启动失败：20 秒内未通过健康检查"
echo "--- 服务状态 ---"
$SUDO systemctl status "$SERVICE" --no-pager || true
echo "--- 最近日志 ---"
$SUDO journalctl -u "$SERVICE" -n 20 --no-pager || true
exit 1
