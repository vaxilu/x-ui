# x-ui

简体中文 | [繁體中文](README.zh-TW.md) | [English](README.en-US.md) | [العربية](README.ar.md)

支持多节点、多协议、多用户的代理管理面板。

## 功能

- 一个面板管理多台节点，查看节点是否在线和负载
- 用户、套餐和节点分组，可按套餐设置总流量、限速和设备数
- 已用流量可按套餐每月自动重置
- 用户订阅，支持通用链接、Clash、Stash 和 sing-box 格式
- VLESS、VMess、Trojan、Shadowsocks 协议，支持 REALITY
- 证书自动申请与续期，也可上传已有证书
- 面板自带网页，可在设置中选择证书启用 HTTPS
- 提供重置管理员密码和关闭 HTTPS 的命令
- SQLite 和 MySQL 数据库
- 适配手机的网页界面，支持多语言和深色模式

## 安装

需要使用 systemd 的 Linux（amd64 或 arm64），用 root 运行：

```bash
bash <(curl -Ls https://raw.githubusercontent.com/vaxilu/x-ui/main/install-panel.sh)
```

1. 按提示设置管理员的用户名和密码，直接回车使用 `admin` 和随机密码。安装完成后会显示访问地址和账号，默认端口是 54321。
2. 在节点页面点击「添加节点」，保存后复制安装命令，到节点服务器上用 root 运行。节点服务器要能访问面板地址，面板和节点可以装在同一台服务器上。

旧版 0.3.x 的数据与新版不兼容，不能直接升级。要在同一台服务器上改用新版，请先备份并卸载旧版，卸载会删除旧版的全部数据。

## 更新

运行 `x-ui update` 更新面板（1.0.0 请重新运行安装命令），节点服务端会自动更新到相同版本，不中断代理。在命令末尾加上版本号可以安装指定版本，如 `x-ui update 1.0.1`。

Xray 内核在节点页面点击「更新内核」更新，更新时代理会短暂中断。

## 维护命令

| 命令 | 作用 |
|---|---|
| `x-ui` | 查看全部命令 |
| `x-ui status` | 查看运行状态和配置 |
| `x-ui start` | 启动面板 |
| `x-ui stop` | 停止面板 |
| `x-ui restart` | 重启面板 |
| `x-ui log` | 查看日志 |
| `x-ui update` | 更新面板 |
| `x-ui set-port 8080` | 修改面板端口 |
| `x-ui reset-password` | 随机重置管理员密码 |
| `x-ui reset-password -input` | 自己输入新的管理员密码 |
| `x-ui disable-https` | 关闭面板的 HTTPS |
| `x-ui backup` | 备份配置和 SQLite 数据库 |
| `x-ui uninstall` | 卸载面板，保留配置和数据 |

修改端口后，需要在每个节点上重新运行安装命令，用户需要重新导入订阅。

恢复备份时，先运行 `x-ui stop`，把备份文件解压到 `/etc/x-ui`，再运行 `x-ui start`。使用 MySQL 时备份中只有配置文件，数据库请用 `mysqldump` 备份。

配置文件是 `/etc/x-ui/x-ui.conf`，修改后运行 `x-ui restart`。改用 MySQL 不会迁移已有数据，需要运行 `x-ui reset-password` 获取新密码。

## 卸载

```bash
# 卸载面板，保留 /etc/x-ui 中的配置和数据
bash <(curl -Ls https://raw.githubusercontent.com/vaxilu/x-ui/main/install-panel.sh) uninstall

# 卸载节点，在节点服务器上运行
bash <(curl -Ls https://raw.githubusercontent.com/vaxilu/x-ui/main/install-server.sh) uninstall
```

## 界面截图

| 节点 | 用户 |
|---|---|
| ![节点](media/zh-CN/nodes.png) | ![用户](media/zh-CN/users.png) |
| **套餐** | **证书** |
| ![套餐](media/zh-CN/plans.png) | ![证书](media/zh-CN/certificates.png) |

## 安装旧版

旧版 0.3.2 不再更新，仍可安装：

```bash
bash <(curl -Ls https://raw.githubusercontent.com/vaxilu/x-ui/0.3.2/install.sh) 0.3.2
```

旧版的代码和使用说明见 [0.3.2](https://github.com/vaxilu/x-ui/tree/0.3.2)。

## Star 趋势

[![Star 趋势](https://api.star-history.com/svg?repos=vaxilu/x-ui&type=Date)](https://star-history.com/#vaxilu/x-ui&Date)

## 许可证

[GPL-3.0](LICENSE)
