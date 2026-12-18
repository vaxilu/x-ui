#!/bin/bash
# 安装或更新面板：install-panel.sh [版本]，不写版本时安装最新版本
# 卸载面板：      install-panel.sh uninstall，保留配置和数据

set -euo pipefail

REPO=https://github.com/vaxilu/x-ui
BIN_DIR=/usr/local/x-ui
CONF_DIR=/etc/x-ui
UNIT=/etc/systemd/system/x-ui.service

die() {
    echo "错误：$*" >&2
    exit 1
}

# 0.3.x 的程序目录里有 bin/，数据目录里只有数据库，没有 x-ui.conf
check_legacy() {
    if [[ -d $BIN_DIR/bin || (-e $CONF_DIR/x-ui.db && ! -e $CONF_DIR/x-ui.conf) ]]; then
        die "检测到旧版 x-ui。新版与旧版的数据不兼容，不能直接升级。
本次没有改动旧版，可以继续使用。
如需改用新版：
  1. 备份 $CONF_DIR/x-ui.db
  2. 执行 x-ui uninstall 卸载旧版，会删除旧版的全部数据
  3. 重新运行本脚本"
    fi
}

uninstall() {
    systemctl disable --now x-ui 2>/dev/null || true
    rm -rf "$BIN_DIR" "$UNIT" /usr/bin/x-ui
    systemctl daemon-reload
    echo "面板已卸载，配置和数据保留在 $CONF_DIR"
}

install_panel() {
    local version=$1 arch url tmp fresh='' password=''

    case $(uname -m) in
        x86_64 | amd64) arch=amd64 ;;
        aarch64 | arm64) arch=arm64 ;;
        *) die "不支持的架构 $(uname -m)，只支持 amd64 和 arm64" ;;
    esac
    if [[ $version == latest ]]; then
        url=$REPO/releases/latest/download
    else
        url=$REPO/releases/download/$version
    fi

    tmp=$(mktemp -d)
    trap "rm -rf '$tmp'" EXIT
    echo "正在下载面板（${version}，${arch}）"
    curl -fL --retry 3 -o "$tmp/x-ui.tar.gz" "$url/x-ui-panel-linux-$arch.tar.gz" ||
        die "下载失败，请确认版本存在，并且服务器能访问 GitHub"
    tar -xzf "$tmp/x-ui.tar.gz" -C "$tmp"

    [[ -e $CONF_DIR/x-ui.conf ]] || fresh=1
    mkdir -p "$BIN_DIR"
    install -m 755 "$tmp/x-ui/x-ui" "$BIN_DIR/x-ui"
    install -m 644 "$tmp/x-ui/x-ui.service" "$UNIT"
    ln -sfn "$BIN_DIR/x-ui" /usr/bin/x-ui
    systemctl daemon-reload
    systemctl enable x-ui
    systemctl restart x-ui

    if [[ $fresh ]]; then
        # 首次启动要先建库和创建管理员，完成前重置密码会失败
        for _ in {1..30}; do
            password=$("$BIN_DIR/x-ui" reset-password 2>/dev/null) && break
            sleep 1
        done
    fi
    # 启动失败的进程会立即退出，稍等再看状态
    sleep 2
    systemctl is-active --quiet x-ui || die "面板启动失败，执行 journalctl -u x-ui -n 50 查看原因"

    echo
    echo "面板安装完成，正在运行"
    if [[ $fresh ]]; then
        echo "访问地址: http://服务器IP:54321"
        echo "${password:-获取初始密码失败，请执行 x-ui reset-password}"
    fi
    echo
    echo "配置文件: $CONF_DIR/x-ui.conf，修改后执行 systemctl restart x-ui"
    echo "查看日志: journalctl -u x-ui -f"
    echo "重置密码: x-ui reset-password"
}

main() {
    [[ $EUID -eq 0 ]] || die "请使用 root 用户运行"
    command -v systemctl >/dev/null || die "只支持使用 systemd 的系统"
    check_legacy
    if [[ ${1:-} == uninstall ]]; then
        uninstall
    else
        install_panel "${1:-latest}"
    fi
}

main "$@"
