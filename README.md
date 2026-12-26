# <img src="package/icons/64.png" width="40" height="40" alt="WireGuard"> SynoWG · synology-wireguard-r1000

[![Build DSM 7.4 r1000](https://github.com/sudogeeker/synology-wireguard-r1000/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/sudogeeker/synology-wireguard-r1000/actions/workflows/ci.yml)

在 **Synology DS723+** 上用 Linux 核心執行 WireGuard，從 DSM 主選單或 `synowg` 管理多條隧道。預設由 NAS 主動連到既有公網 WireGuard 伺服器。NAS 沿用 DSM 的預設閘道及 DNS，只加入經核對的分流路由。選用的 IPv4 Gateway 可將指定來源轉送至直連 LAN，並選擇是否做 NAT。

**1.0.0-0006** 可為每條隧道設定握手逾時自動換埠。連線只需預覽路由並套用，首次握手後可選擇開機自啟。測試服務改為按需執行。使用者已在 DS723+ 開啟 0004 的管理頁，0006 尚待實機驗收。[測試報告](docs/TEST-REPORT.md) · [實機清單](docs/ACCEPTANCE.md)

## 一鍵安裝

同一行可全新安裝或從 0001 至 0005 升級，含本機管理工具授權。更新會短暫停用受管隧道。

從 LAN 以 DSM 管理員登入測試 NAS，複製整行執行。若 `sudo` 提示密碼，在 NAS 終端機輸入。

```sh
sudo /bin/sh -ec 'PATH=/usr/syno/bin:/usr/sbin:/usr/bin:/sbin:/bin; f=$(mktemp /root/synowg.XXXXXXXX); trap "rm -f $f" EXIT; curl -q -f --retry 2 --max-time 180 -o "$f" https://raw.githubusercontent.com/sudogeeker/synology-wireguard-r1000/3c2250d48965683c16af3fef9ab821f6dc6bacf3/SynoWG-install.sh; echo "0bfcbeab3bd703958e1a392f7db5e617018d5d3c4ee2a954cb07aeaeb770a560  $f" | sha256sum -c -; /bin/sh "$f" --upgrade-helper'
```

NAS 會匿名下載、核對 SHA-256、安裝 SPK 並檢查桌面入口。新安裝會初始化管理服務。既有管理服務會自行驗證 Ed25519 簽章、平台、版號、核心模組與程式摘要後切換版本，沿用原授權與加密設定。看到 `helper=1.0.0-0006 active=true module_ready=true` 後，從 DSM **主選單 → SynoWG** 開啟。也可在相同的 DSM 網址和連接埠開啟 `/webman/3rdparty/SynoWG/index.cgi`。[入口檢查](docs/INSTALL.md#桌面入口檢查)

[安裝器、簽章與對應原始碼](https://github.com/sudogeeker/synology-wireguard-r1000/tree/3c2250d48965683c16af3fef9ab821f6dc6bacf3) · [驗證與離線安裝](docs/INSTALL.md) · [權限](docs/SECURITY.md) · [撤銷與卸載](docs/RECOVERY.md)

## 平台與版本

| 項目 | 目標或建置結果 |
| --- | --- |
| NAS | DS723+，AMD Ryzen R1600，x86_64，`r1000`。安裝及啟動檢查會拒絕 `r1000nk`。 |
| DSM | 7.4.1-90080 Update 2。授權及開機時重新核對機型、DSM 版本和核心。 |
| 官方工具鏈 | Synology DSM 7.4 r1000 Toolkit 90074，GCC 12.2.0 |
| 核心模組 | `wireguard.ko` 1.0.20220627，`4.4.302+ SMP mod_unload` |
| 工具 | `wg` 和 Linux `wg-quick` 1.0.20260223，限核心介面 |
| 管理介面 | 繁體中文、简体中文、English。沿用 DSM 登入並核對管理員群組及應用程式權限。 |

模組和工具均從固定的上游原始碼編譯。執行環境只需 DSM 主機。核心拒載時管理工具會回報失敗，隧道會停止。套件啟動、模組就緒、介面啟動、Peer 最近握手及實際服務可達各有自己的狀態。

![繁中管理頁顯示實驗室的核心介面、Peer 握手、RX、TX、服務測試和自啟狀態](docs/images/connected.png)

畫面取自 Chromium 連到隔離客體內的 SPK。位址、握手與流量均來自測試隧道。[手機版畫面](docs/images/mobile.png) · [自動換埠設定](docs/images/watchdog.png)

## 隧道設定

1. 建立 `wg0` 並儲存隧道位址。NAS 本機產生金鑰後，從「公鑰」複製公鑰或伺服器 Peer 片段。也能直接匯入標準 `.conf`。
2. 按「新增對端」，填入公鑰與 AllowedIPs。NAS 主動連出時填 Endpoint，新對端預設 Keepalive 25 秒。留空 Endpoint 時，由對端先連入。監聽埠留空時由核心自動選擇，啟動後在介面名稱下方查看 UDP 埠號。
3. 按「立即連線」，核對路由並套用。介面啟動後可關閉管理頁。看到近期握手及收發量後，可開啟「開機自啟」。若要測試指定 IP 或 TCP 埠，點選「測試服務」。
4. 從「對端」查看各 Peer 的握手與流量。「備份」可建立加密備份、還原指定備份、去密匯出或刪除隧道。[操作步驟](docs/INSTALL.md#從-gui-建立與驗證)

## 握手逾時自動換埠

在隧道總覽按「自動換埠」，選擇 3、5、10 分鐘或輸入自訂分鐘數。預設關閉。以 5 分鐘為例，任一對端距離上次握手達 5 分鐘，管理工具就執行 `wg set wg0 listen-port 0`，由核心重選本機 UDP 埠。從未握手的對端從首次檢查開始計時。每次換埠後，整個介面冷卻相同時間。

```sh
sudo synowg watchdog wg0 5
sudo synowg watchdog wg0 0
```

第一行啟用，第二行關閉。換埠會保留隧道、對端、金鑰、路由與已儲存的 ListenPort。固定埠接收入站連線的介面可保持關閉。[設定與實際埠號](docs/INSTALL.md#握手逾時自動換埠)

SPK 與 CGI 以低權限執行。管理員另行授權的 root 元件只接受本機 Unix socket 的固定操作，擁有獨立的執行檔、核心模組、配置和服務單元。相容升級需要驗證版本和專案簽章。一般匯出會省略私鑰與 PSK，含秘密的備份以加密方式保存在 NAS，備份與還原都要再次驗證管理員身分。[權限與網路](docs/SECURITY.md) · [升級、備份及卸載](docs/RECOVERY.md)

## 連線範例

以 `10.77.0.1` 為公網 WireGuard 伺服器的隧道位址。NAS 是 `10.77.0.2`，遠端用戶端是 `10.77.0.3`。兩者都主動連到伺服器，伺服器只允許授權的 Peer 之間轉送。將範例中的 Endpoint 及金鑰占位文字換成各裝置的實際資料。

| 設定 | Peer 的 AllowedIPs |
| --- | --- |
| [NAS Endpoint](docs/examples/nas.conf.example) | 伺服器與授權用戶端 `10.77.0.1/32, 10.77.0.3/32`，`PersistentKeepalive = 25` |
| [公網中繼伺服器](docs/examples/server.conf.example) | NAS Peer 設 `10.77.0.2/32`，另一個用戶端 Peer 設 `10.77.0.3/32` |
| [官方 WireGuard Client](docs/examples/client.conf.example) | 透過伺服器到達 `10.77.0.1/32, 10.77.0.2/32` |

預設 Endpoint 模式阻擋經該介面的轉送，保留全機 `ip_forward` 原值。Gateway 模式另選授權來源、LAN 介面和目的網段。匯入只接受明列的設定欄位，會拒絕指令鉤子、未知欄位、全域路由及衝突網段。[欄位與 Gateway 設定](docs/INSTALL.md#匯入及編輯)

## 管理命令

`synowg` 安裝於 `/usr/local/bin/synowg`。以下使用已填入金鑰、屬於 root 且權限為 `0600` 的實驗室設定。GUI 新建隧道可直接在 NAS 產生私鑰。

```sh
sudo synowg preflight
sudo synowg import wg0 /root/wg0.conf
sudo synowg preview wg0
sudo synowg up wg0
sudo synowg enable wg0
sudo synowg status
sudo synowg doctor
sudo synowg restart wg0
sudo synowg disable wg0
sudo synowg down wg0
```

`synowg --json status` 可讀取每個 Peer 的握手時間及 RX、TX。按需執行 `sudo synowg test wg0 10.77.0.1` 或 `sudo synowg test wg0 10.77.0.1:443`。`synowg --help` 列出 Peer、Gateway、備份、復原、去密匯出、日誌與撤銷命令。另附的 `wg-quick` 可由管理員手動測試獨立的暫時隧道。[手動工具用法](docs/INSTALL.md#管理員手動使用-wg-quick)

## 建置與驗證

在可執行 `chroot` 的 Linux 開發機準備 Go 1.26.12 與建置依賴。ARM64 另需 x86_64 的 QEMU binfmt。主要流程、工具鏈來源、版本鎖定、授權與簽章操作見[建置文件](docs/BUILD.md)。

```sh
make verify-source
make build
make test
make package
(cd artifacts && sha256sum -c SHA256SUMS)
```

- `make test-linux` 在新的 PID、mount 及網路命名空間中測試真實的 Linux 核心 WireGuard。
- `make test-qemu` 重建 Synology GPL 核心，以獨立客體測試發行模組、SPK 腳本、管理介面及換埠後的雙向傳輸。
- `make test-e2e` 以真實 systemd、SSH、sudo、HTTPS、Chromium 及獨立 Linux Peer 驗證跨核心開機生命週期。DSM 帳戶、會話與套件控制環境由測試資料提供。
- `make clean` 移除建置輸出，保留下載與 SDK 快取。`make distclean` 另移除工具鏈、快取與實驗室磁碟。

GitHub Actions 在每次推送 `main` 或提出 pull request 時編譯並測試。選擇 **Run workflow** 並啟用 `lab` 可跑完整的隔離客體與跨核心驗收。[工作流程](.github/workflows/ci.yml) · [CI 紀錄](https://github.com/sudogeeker/synology-wireguard-r1000/actions)

## 上游與授權

本專案保留 Andreas Runfalk 原始提交歷史、MIT 授權及適用的 DSM 修補。WireGuard 核心模組、工具與 wg-quick 採 GPL-2.0。發行包提供對應原始碼、修補及授權。WireGuard 是 Jason A. Donenfeld 的註冊商標。

- 上游專案及開發參考。[runfalk](https://github.com/runfalk/synology-wireguard) · [vegardit](https://github.com/vegardit/synology-wireguard) · [BlackVoid](https://www.blackvoid.club/wireguard-spk-for-your-synology-nas/)
- 固定版本的上游。[wireguard-linux-compat 1.0.20220627](https://git.zx2c4.com/wireguard-linux-compat/tag/?h=v1.0.20220627) · [wireguard-tools 1.0.20260223](https://git.zx2c4.com/wireguard-tools/tag/?h=v1.0.20260223)
- 編譯工具與授權。[Synology 7.4 toolkit](https://archive.synology.com/download/ToolChain/toolkit/7.4) · [LICENSE](LICENSE) · [NOTICE](package/NOTICE)
