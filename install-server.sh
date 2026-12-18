#!/bin/bash
# 安装节点：install-server.sh <面板地址> <令牌> <版本>，完整命令从面板复制
# 卸载节点：install-server.sh uninstall
# 只安装服务端；内核由服务端下载。之后服务端自动更新到与面板相同的版本，内核更新到面板中指定的版本

set -euo pipefail

REPO=https://github.com/vaxilu/x-ui
BIN_DIR=/usr/local/x-ui-server
CONF_DIR=/etc/x-ui-server
UNIT=/etc/systemd/system/x-ui-server.service

die() {
    echo "错误：$*" >&2
    exit 1
}

uninstall() {
    systemctl disable --now x-ui-server 2>/dev/null || true
    rm -rf "$BIN_DIR" "$CONF_DIR" "$UNIT"
    systemctl daemon-reload
    echo "节点已卸载"
}

install_server() {
    local panel_url=${1:-} token=${2:-} version=${3:-} arch tmp
    [[ $panel_url =~ ^https?://[^[:space:]]+$ && $token =~ ^[0-9a-f]{64}$ && $version =~ ^[0-9A-Za-z][0-9A-Za-z.-]*$ ]] ||
        die "参数不正确，请从面板重新复制安装命令"

    case $(uname -m) in
        x86_64 | amd64) arch=amd64 ;;
        aarch64 | arm64) arch=arm64 ;;
        *) die "不支持的架构 $(uname -m)，只支持 amd64 和 arm64" ;;
    esac

    tmp=$(mktemp -d)
    trap "rm -rf '$tmp'" EXIT
    echo "正在下载节点服务端（${version}，${arch}）"
    curl -fL --retry 3 -o "$tmp/x-ui-server.tar.gz" "$REPO/releases/download/$version/x-ui-server-linux-$arch.tar.gz" ||
        die "下载失败，请确认版本存在，并且服务器能访问 GitHub"
    tar -xzf "$tmp/x-ui-server.tar.gz" -C "$tmp"

    mkdir -p "$BIN_DIR"
    install -m 755 "$tmp/x-ui-server/x-ui-server" "$BIN_DIR/x-ui-server"
    install -m 644 "$tmp/x-ui-server/x-ui-server.service" "$UNIT"
    install -d -m 700 "$CONF_DIR"
    (umask 077 && printf 'panel_url = %s\ntoken = %s\n' "$panel_url" "$token" >"$tmp/server.conf")
    install -m 600 "$tmp/server.conf" "$CONF_DIR/server.conf"
    systemctl daemon-reload
    systemctl enable x-ui-server
    systemctl restart x-ui-server

    # 启动失败的进程会立即退出，稍等再看状态
    sleep 2
    systemctl is-active --quiet x-ui-server || die "节点启动失败，执行 journalctl -u x-ui-server -n 50 查看原因"

    echo
    echo "节点安装完成，正在下载内核，请稍后在面板查看是否在线"
    echo "查看日志: journalctl -u x-ui-server -f"
}

main() {
    [[ $EUID -eq 0 ]] || die "请使用 root 用户运行"
    command -v systemctl >/dev/null || die "只支持使用 systemd 的系统"
    if [[ ${1:-} == uninstall ]]; then
        uninstall
    else
        install_server "$@"
    fi
}

main "$@"
