# x-ui

[简体中文](README.md) | 繁體中文 | [English](README.en-US.md) | [العربية](README.ar.md)

支援多節點、多協定、多使用者的代理管理面板。

## 功能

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

## 安裝

需要使用 systemd 的 Linux（amd64 或 arm64），以 root 執行：

```bash
bash <(curl -Ls https://raw.githubusercontent.com/vaxilu/x-ui/main/install-panel.sh)
```

1. 依提示設定管理員的使用者名稱和密碼，直接按 Enter 則使用 `admin` 和隨機密碼。安裝完成後會顯示存取位址和帳號，預設連接埠是 54321。
2. 在節點頁面點擊「新增節點」，儲存後複製安裝指令，到節點伺服器上以 root 執行。節點伺服器要能存取面板位址，面板和節點可以裝在同一台伺服器上。

舊版 0.3.x 的資料與新版不相容，無法直接升級。要在同一台伺服器上改用新版，請先備份並解除安裝舊版，解除安裝會刪除舊版的全部資料。

## 更新

執行 `x-ui update` 更新面板（1.0.0 請重新執行安裝指令），節點服務端會自動更新到相同版本，不中斷代理。在指令末尾加上版本號可以安裝指定版本，如 `x-ui update 1.0.1`。

Xray 核心在節點頁面點擊「更新核心」更新，更新時代理會短暫中斷。

## 維護指令

| 指令 | 作用 |
|---|---|
| `x-ui` | 查看全部指令 |
| `x-ui status` | 查看執行狀態和設定 |
| `x-ui start` | 啟動面板 |
| `x-ui stop` | 停止面板 |
| `x-ui restart` | 重新啟動面板 |
| `x-ui log` | 查看日誌 |
| `x-ui update` | 更新面板 |
| `x-ui set-port 8080` | 修改面板連接埠 |
| `x-ui reset-password` | 隨機重設管理員密碼 |
| `x-ui reset-password -input` | 自行輸入新的管理員密碼 |
| `x-ui disable-https` | 關閉面板的 HTTPS |
| `x-ui backup` | 備份設定和 SQLite 資料庫 |
| `x-ui uninstall` | 解除安裝面板，保留設定和資料 |

修改連接埠後，需要在每個節點上重新執行安裝指令，使用者需要重新匯入訂閱。

還原備份時，先執行 `x-ui stop`，把備份檔解壓縮到 `/etc/x-ui`，再執行 `x-ui start`。使用 MySQL 時備份中只有設定檔，資料庫請用 `mysqldump` 備份。

設定檔是 `/etc/x-ui/x-ui.conf`，修改後執行 `x-ui restart`。改用 MySQL 不會遷移既有資料，需要執行 `x-ui reset-password` 取得新密碼。

## 解除安裝

```bash
# 解除安裝面板，保留 /etc/x-ui 中的設定和資料
bash <(curl -Ls https://raw.githubusercontent.com/vaxilu/x-ui/main/install-panel.sh) uninstall

# 解除安裝節點，在節點伺服器上執行
bash <(curl -Ls https://raw.githubusercontent.com/vaxilu/x-ui/main/install-server.sh) uninstall
```

## 介面截圖

| 節點 | 使用者 |
|---|---|
| ![節點](media/zh-TW/nodes.png) | ![使用者](media/zh-TW/users.png) |
| **方案** | **憑證** |
| ![方案](media/zh-TW/plans.png) | ![憑證](media/zh-TW/certificates.png) |

## 安裝舊版

舊版 0.3.2 不再更新，仍可安裝：

```bash
bash <(curl -Ls https://raw.githubusercontent.com/vaxilu/x-ui/0.3.2/install.sh) 0.3.2
```

舊版的程式碼和使用說明（簡體中文）見 [0.3.2](https://github.com/vaxilu/x-ui/tree/0.3.2)。

## Star 趨勢

[![Star 趨勢](https://api.star-history.com/svg?repos=vaxilu/x-ui&type=Date)](https://star-history.com/#vaxilu/x-ui&Date)

## 授權條款

[GPL-3.0](LICENSE)
