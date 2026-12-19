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

# 读取初始的用户名和密码。只接受 ASCII 可见字符：终端编码不同时，其他字符可能与浏览器输入的不一致
read_account() {
    local LC_ALL=C again
    while true; do
        read -rp "设置管理员用户名（直接回车使用 admin）: " username
        username=${username:-admin}
        [[ $username =~ ^[!-~]{1,64}$ ]] && break
        echo "用户名只能使用英文字母、数字和符号，最长 64 个字符"
    done
    while true; do
        IFS= read -rsp "设置管理员密码（直接回车随机生成）: " password
        echo
        [[ -n $password ]] || break
        if [[ ! $password =~ ^[!-~]{8,72}$ ]]; then
            echo "密码为 8～72 个字符，只能使用英文字母、数字和符号"
            continue
        fi
        IFS= read -rsp "再次输入密码: " again
        echo
        [[ $password == "$again" ]] && break
        echo "两次输入的密码不一致"
    done
}

# 调用本机面板的接口：api <方法> <路径> <令牌> [内容]。令牌和内容不出现在命令行参数里
api() {
    curl -sf --noproxy '*' -X "$1" -K <(printf 'header = "Authorization: Bearer %s"\n' "$3") \
        -H 'Content-Type: application/json' --data-binary @<(printf '%s' "${4:-}") "http://127.0.0.1:54321/api$2"
}

# 把初始账号 admin 改成指定的用户名和密码：set_account <当前密码> <用户名> <新密码>，新密码为空时不改
set_account() {
    local token id body username=$2 password=$3
    for _ in {1..30}; do
        token=$(api POST /login '' "{\"username\":\"admin\",\"password\":\"$1\"}") && break
        sleep 1
    done
    token=$(sed -n 's/.*"token":"\([^"]*\)".*/\1/p' <<<"$token")
    id=$(api GET /me "$token" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
    [[ $token && $id ]] || return 1
    username=${username//\\/\\\\} password=${password//\\/\\\\}
    username=${username//\"/\\\"} password=${password//\"/\\\"}
    body="{\"username\":\"$username\",\"password\":\"$password\",\"role\":\"admin\",\"enabled\":true}"
    api PUT "/users/$id" "$token" "$body" >/dev/null
}

# 设置并显示初始账号，使用 install_panel 中的变量
show_account() {
    # 输出格式为「用户 admin 的新密码: 密码（只显示这一次）」
    initial=${initial#*: }
    initial=${initial%%（*}
    if [[ -z $initial ]]; then
        echo "获取初始密码失败，请执行 x-ui reset-password"
        return
    fi
    if [[ $username != admin || $password ]] && ! set_account "$initial" "$username" "$password"; then
        echo "设置用户名和密码失败，请先用下面的账号登录，再到用户页面修改"
        username=admin password=''
    fi
    echo "用户名: $username"
    if [[ $password ]]; then
        echo "密码: 安装时输入的密码"
    else
        echo "密码: $initial（只显示这一次）"
    fi
}

install_panel() {
    local version=$1 arch url tmp fresh='' username=admin password='' initial=''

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

    [[ -e $CONF_DIR/x-ui.conf ]] || fresh=1
    # 没有终端时不提问，使用默认值
    if [[ $fresh && -t 0 ]]; then
        read_account
    fi

    tmp=$(mktemp -d)
    trap "rm -rf '$tmp'" EXIT
    echo "正在下载面板（${version}，${arch}）"
    curl -fL --retry 3 -o "$tmp/x-ui.tar.gz" "$url/x-ui-panel-linux-$arch.tar.gz" ||
        die "下载失败，请确认版本存在，并且服务器能访问 GitHub"
    tar -xzf "$tmp/x-ui.tar.gz" -C "$tmp"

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
            initial=$("$BIN_DIR/x-ui" reset-password 2>/dev/null) && break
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
        show_account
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
