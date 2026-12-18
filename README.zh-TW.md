# x-ui

[简体中文](README.md) | 繁體中文 | [English](README.en-US.md) | [العربية](README.ar.md)

支援多節點、多協定、多使用者的代理管理面板。

> **新版正在重構開發中，暫時無法安裝使用。** `main` 分支是新版程式碼，功能和資料結構隨時可能變動。

## 新版功能

- 一個面板管理多台節點，查看節點是否在線和負載
- 使用者、方案和節點分組，可依方案設定總流量、限速和裝置數
- 已用流量可依方案每月自動重設
- 使用者訂閱，支援通用連結、Clash、Stash 和 sing-box 格式
- VLESS、VMess、Trojan、Shadowsocks 協定，支援 REALITY
- 憑證自動申請與續期，也可上傳既有憑證
- 面板內建網頁，可在設定中選擇憑證啟用 HTTPS
- 提供重設管理員密碼和關閉 HTTPS 的指令
- SQLite 和 MySQL 資料庫
- 適合手機使用的網頁介面，支援多語言和深色模式

新版與舊版 0.3.x 的資料不相容，無法直接升級。

## 介面截圖

| 節點 | 使用者 |
|---|---|
| ![節點](media/zh-TW/nodes.png) | ![使用者](media/zh-TW/users.png) |
| **方案** | **憑證** |
| ![方案](media/zh-TW/plans.png) | ![憑證](media/zh-TW/certificates.png) |

## 安裝舊版

目前可安裝的版本是 0.3.2：

```bash
bash <(curl -Ls https://raw.githubusercontent.com/vaxilu/x-ui/0.3.2/install.sh) 0.3.2
```

舊版的程式碼和使用說明（簡體中文）見 [0.3.2](https://github.com/vaxilu/x-ui/tree/0.3.2)。

## Star 趨勢

[![Star 趨勢](https://api.star-history.com/svg?repos=vaxilu/x-ui&type=Date)](https://star-history.com/#vaxilu/x-ui&Date)

## 授權條款

[GPL-3.0](LICENSE)
