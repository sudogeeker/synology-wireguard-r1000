# SynoWG 1.0.0-0006 測試報告

2026-12-26，目標為 DS723+、r1000、DSM 7.4.1-90080 Update 2。以下使用隔離 Linux 命名空間和 QEMU 客體。**0006 仍待 DS723+ 實機驗收。** 使用者先前在 DS723+ 確認 0004 的核心預檢與已登入管理頁可用。[前版紀錄](https://github.com/sudogeeker/synology-wireguard-r1000/blob/fac8c308d47ae68a084b138e81ceec174bee7559/docs/TEST-REPORT.md) · [實機驗收清單](ACCEPTANCE.md)

## 握手逾時換埠

QEMU 執行以 Synology GPL 90080 原始碼重建的 x86_64 `4.4.302+` 核心，載入本次發行的 `wireguard.ko`。測試使用核心實際時間與獨立 WireGuard Peer。

| 操作 | 觀察 |
| --- | --- |
| `wg0` 先握手，再中斷對端網路。另啟動從未握手的 `wg2`，省略 Endpoint，指定 `ListenPort = 51828` 和 `Table = off`。 | 兩條隧道均可直接啟動。重複設定 1 分鐘成功，負數與 65536 遭拒。 |
| 兩條隧道均啟用 1 分鐘換埠。 | 第 62 秒觀察到兩條隧道均已換埠。日誌各記錄一次 `watchdog-port ok`，冷卻期間埠號穩定。 |
| 恢復網路並雙向 ping。 | 雙向傳輸成功，對端學到 `wg0` 新埠。兩條介面索引、主路由表、iptables 規則與加密設定檔摘要比對一致。 |
| 關閉換埠，持續觀察到第 132 秒以後。 | 兩介面仍在運行，埠號維持。匯出 `wg2` 仍為 `ListenPort = 51828`。 |

另在 Linux 6.12.121 ARM64 獨立 netns 用可控的檢查時間驅動真實核心。第 59 秒重建管理程序後保持原埠，第 60 秒換一次，第 119 秒再重建管理程序仍在冷卻，第 120 秒再換。關閉後推進至第 10 分鐘仍維持原介面和當前埠。Go 單元測試涵蓋空 Peer 清單、首次等待，以及同一介面多個對端中只有一個逾時。[客體測試](../tests/qemu/lifecycle.sh) · [Linux 測試](../internal/synowg/linux_test.go) · [門檻測試](../internal/synowg/lifecycle_test.go)

## 設定與網路

- Linux 6.12.121 的 IPv4 雙向測試記錄到 RX 476 B、TX 564 B。另一條 IPv6 隧道同時留空 Endpoint 與 ListenPort，由對端發起握手。另驗證未握手、已握手但 TCP 服務不可達、重複啟停、同名介面保護、路由衝突、金鑰權限與去密匯出。
- 注入套用 MTU 失敗後，程式回傳錯誤並清除本次建立的介面和規則。再次啟動採用剛選定的 MTU 1380。另驗證手動還原指定備份，以及舊版正在使用的編輯設定遷移。
- 重建的 4.4.302+ 核心拒絕錯誤 vermagic。正式模組配合 `wg-quick` 完成握手、雙向資料傳輸與三輪建立及刪除。套件測試涵蓋依賴缺失、平台不符、延遲 DNS、停止重試、網路重連、介面消失復原與模擬 DSM 版本變更。
- 兩種核心皆測試 Gateway 的授權來源、LAN 與 NAT。Linux netns 另驗證 `ip_forward` 初值 0 和 1、既有轉送規則及未授權流量。

## 建置與模擬

- 官方 r1000 Toolkit 90074 由固定來源重編 `wireguard.ko` 1.0.20220627 與 `wg`、`wg-quick` 1.0.20260223，三項與 0005 逐位元組相同。`make verify-source` 驗證來源摘要與上游簽署標籤。`make test package` 通過原生符號、重複封裝、簽章、權限與生命週期腳本檢查。
- Go 測試、race、vet、ShellCheck 與 JavaScript 語法檢查通過。低權限 DSM SDK `JSConfigParser` 可讀管理員選單、CGI 與八種尺寸圖示。Chromium 使用模擬資料測試繁中、簡中、英文各 17 種視窗寬度。
- 客體的 DSM 帳戶、會話、套件中心及應用程式規則使用測試資料。SDK 權限查詢、套件 CGI、WireGuard、Linux 路由與防火牆實際執行。正式 DSM 的 synoscgi、systemd、官方手機用戶端、QuickConnect 與其他套件共存列入實機驗收。

## 安裝與升級

以隔離客體內的 Synology Toolkit curl、HTTPS、nginx 與低權限 SCGI 測試站執行一行安裝。客體使用與發行檔相同的單檔內容，下載網址改成本機測試站。安裝器已在 root 環境執行。

- 全新安裝、重跑與離線安裝成功。HTTP 404、傳輸內容損壞、套件副本異動、缺少 Web 入口或圖示回傳 HTML 均可識別。nginx 將匿名 403 和 404 換成相同頁面時，安裝器標記管理員驗證結果為待確認。
- 以已發布的 0001 至 0005 安裝器逐版更新，最後從 0005 升級至 0006。原監督程序、授權識別碼及加密設定摘要均保留。模擬管理員登入後，首頁驗證與狀態均回傳 200。匿名、非管理員、失效會話、ACL 拒絕、錯誤 token 和跨站狀態請求均遭拒。
- 獨立測試金鑰簽署的相容更新經再次登入成功啟用。平台不符、未驗證、舊版及重複更新遭拒。另檢查舊版回滾命令已移除，普通套件帳戶和 Web 帳戶無法改寫管理工具、服務單元及生效設定。

[安裝器測試](../tests/qemu/installer.sh) · [更新測試](../tests/qemu/upgrade.sh)

## 管理頁與實際隧道

Chromium 156 透過測試橋接操作客體內的 SPK CGI。畫面截自此次實際執行。[桌面](images/connected.png) · [自動換埠](images/watchdog.png) · [手機](images/mobile.png)

- 從 GUI 產生金鑰、複製伺服器 Peer 片段，新增對端時同時留空 Endpoint 和 ListenPort。直接預覽路由並啟動，未握手時自啟開關停用。設定自動換埠 5 分鐘後，埠號維持原值。對端主動發起握手，雙向計數增加，自啟開關可用。另單次測試 `10.77.0.1` 可達。
- 改用指定 Endpoint 和 Keepalive 25 秒後，首次握手即啟用自啟。驗證兩個介面有獨立的換埠設定、`Table = off` 匯入及去密匯出、拒絕 PostUp、PSK 清除、加密備份與手動還原、二次驗證、刪除和會話過期。經中繼的獨立用戶端可存取客體服務。

[Chromium 測試](../tests/browser/guest.cjs) · [模擬 DSM 生命週期](../tests/qemu/lifecycle.sh)

## 開機與停用

以同一個隔離測試磁碟連續啟動兩次。兩次都在登入管理頁之前完成核心握手、雙向傳輸與獨立用戶端經中繼存取客體 HTTP 服務。每次獨立用戶端都記錄 RX 1180 B、TX 1124 B。第二次啟動後，GUI 仍顯示自動換埠 5 分鐘。透過 GUI 依序關閉換埠與開機自啟，當前介面持續運行。下一次開機後確認隧道保持停用。以 GUI 二次驗證後撤銷並清除，另一個命名空間使用的共用模組持續可用。卸載並再開機後，檢查 CLI、服務單元、管理 socket 和資料目錄均已移除。

上述測試使用模擬套件生命週期。另可執行 `make test-e2e`，透過隔離 TAP 將 4.4.302+ 客體連到 Linux 核心的獨立中繼及用戶端。此流程使用 Debian systemd 252、SSH、sudo 和 HTTPS，逐次清除中繼端上一次的握手狀態，以 SHA-256 比對每個方向各 65,536 B 的資料。[跨核心驗收](../tests/e2e/run.sh) · [登入與操作](../tests/browser/online.cjs)

## 發行檔 SHA-256

| 檔案 | SHA-256 |
| --- | --- |
| `SynoWG-install.sh` | `0bfcbeab3bd703958e1a392f7db5e617018d5d3c4ee2a954cb07aeaeb770a560` |
| `SynoWG-r1000-DSM7.4-1.0.0-0006.spk` | `7dd162cda9000091fc46e66cbc762238d27ed98d2a04a253bc057b75674635fb` |
| `bin/synowg` | `f0ba9d5810b5cf19ddd6dbbacb9a79db5b4ce675fd21a09c9cee778421a6ee31` |
| `ui/index.cgi` | `eea660f0c614fc0e281bde5a0fde1de87029d75632d2ad5507eaf794a91be789` |
| `bin/synowg-app-priv` | `75d4fb8031a00275cd0591c187a2a45d5a957e8993d4fa96b4857e0086e2a8f1` |
| `lib/modules/wireguard.ko` | `c6e40e63a39b5c948620e21a93853158d2c0fe8071e8aa2ac6a4138e0d615b34` |

`COMMIT` 記錄建置所用的原始碼提交。發行清單和單檔安裝器各附 Ed25519 簽章。[重建與驗收命令](BUILD.md) · [安裝與驗簽](INSTALL.md)
