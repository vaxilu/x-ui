# x-ui

简体中文 | [繁體中文](README.zh-TW.md) | [English](README.en-US.md) | [العربية](README.ar.md)

支持多节点、多协议、多用户的代理管理面板。

> **新版正在重构开发中，暂不能安装使用。** `main` 分支是新版代码，功能和数据结构随时可能变动。

## 新版功能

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

新版与旧版 0.3.x 的数据不兼容，不能直接升级。

## 界面截图

| 节点 | 用户 |
|---|---|
| ![节点](media/zh-CN/nodes.png) | ![用户](media/zh-CN/users.png) |
| **套餐** | **证书** |
| ![套餐](media/zh-CN/plans.png) | ![证书](media/zh-CN/certificates.png) |

## 安装旧版

当前可安装的版本是 0.3.2：

```bash
bash <(curl -Ls https://raw.githubusercontent.com/vaxilu/x-ui/0.3.2/install.sh) 0.3.2
```

旧版的代码和使用说明见 [0.3.2](https://github.com/vaxilu/x-ui/tree/0.3.2)。

## Star 趋势

[![Star 趋势](https://api.star-history.com/svg?repos=vaxilu/x-ui&type=Date)](https://star-history.com/#vaxilu/x-ui&Date)

## 许可证

[GPL-3.0](LICENSE)
