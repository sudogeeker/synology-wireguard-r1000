# SynoWG 1.0.0-0003 管理頁診斷測試報告

2026-12-26，臺北時間。目標為 Synology DS723+、r1000、DSM 7.4.1-90080 Update 2。**0002 的實機管理員首頁失敗原因尚未確定。0003 僅完成隔離驗證。** 發行附件 `COMMIT` 提供精確來源提交，`SHA256SUMS.sig` 可驗證整份發行清單。

## 使用者提供的 0002 實機結果

套件版本已從 DSM 核對，原始碼參照 `61cd63b`，現場三支程式的摘要尚未比對。套件中心與記錄中心顯示更新和啟動成功。管理員從主選單與套件中心開啟 `/webman/3rdparty/SynoWG/index.cgi` 都看到 DSM 通用錯誤頁，兩次請求的 HTTP 狀態未知。另一次匿名請求得到 PNG 200 及管理頁 HTML 403。Web 目錄連結及 http 執行權限檢查通過。

控制台未列出該應用程式，資料庫內規則數為零。只有已驗證管理員且 SDK 查詢成功才適用零規則的預設權限。synoscgi 父程序的身分不足以推定 CGI 執行身分。`scgi_intercept_errors on` 可讓多種狀態顯示相同的錯誤頁。[對照版本](https://github.com/sudogeeker/synology-wireguard-r1000/tree/61cd63b563447b5bbea18d632ad43795a989e38f) · [nginx SCGI](https://nginx.org/en/docs/http/ngx_http_scgi_module.html#scgi_intercept_errors) · [error_page](https://nginx.org/en/docs/http/ngx_http_core_module.html#error_page)

## 0003 隔離驗證

執行 `bash tests/qemu/suite.sh installer gui upgrade`。使用 Synology 90080 GPL 核心的無網卡 QEMU 客體。真實 nginx 1.22.1 在客體 loopback 提供 HTTPS，開啟 SCGI 錯誤攔截，403 及 404 共用同一份 HTML。SCGI 轉送程式以 UID 102 執行實際 SPK 的 `index.cgi`。套件管理、systemctl、synoscgi、DSM 登入與權限資料採用替身，權限查詢使用官方 SDK 函式。[客體腳本](../tests/qemu/installer.sh) · [SCGI 測試程式](../tests/qemu/scgi/main.go)

| 檢查 | 客體結果 |
| --- | --- |
| 匿名首頁 | 圖示 200，匿名管理頁 403 且為通用 HTML。安裝器標為 `anonymous=denied cgi_execution=unverified admin_home=unverified admin_status=unverified`。另啟本機觀察器後取得 `env_cookie=1`。 |
| 管理員與零規則 | 合成管理員取得首頁，隨後同源 status POST 取得 `ok=true`、`installed=true`。本機依次觀察到 `cgi_enter=1`、`home=200`、`status=200`。 |
| 非管理員、逾期會話 | 取得相同通用 403 頁。本機分別顯示 `not_admin=3`、`dsm_exit=1`。 |
| DSM 驗證錯誤 | 執行檔缺失、空輸出、非零結束、格式錯誤及未知帳戶分別得到 `dsm_exec=2`、`dsm_empty=0`、`dsm_exit=12`、`dsm_output=1`、`account_lookup=4`。 |
| 應用程式權限 | SDK 無法列出規則、明確拒絕、程式缺失分別得到 `acl_query=2`、`acl_denied=1`、`acl_exec=2`，三者都拒絕存取。 |
| 執行身分與環境 | 在客體直接啟動 CGI 的拒絕測試分辨 `uid_root=0`、`cgi_io=1`、`env_remote=1`、`env_server=1`、`env_port=1`。跨來源 POST 為 `origin=403`。 |
| 診斷通道 | 拒絕同時啟動第二個觀察器。成功、失敗、TERM 中斷均移除短時 socket。輸出檢查通過，未出現合成帳戶、Cookie、請求標頭、來源位址、驗證原始錯誤或輸出。 |
| 更新與重跑 | 從原版 0001 安裝，更新到 0002，修改 CGI 的負向測試在停套件前遭拒。還原後執行固定摘要單行診斷指令，升至 0003。重跑跳過安裝，管理服務 PID、原有 0001 授權程式、版本紀錄及加密設定摘要一致。 |
| GUI 與管理工具 | Chromium 156 經隔離虛擬序列埠操作三語 CGI、建立及驗證隧道、加密備份、還原與會話過期。核心握手、雙向資料及經中繼存取 NAS 測試站通過。未驗證或過舊更新遭拒，簽署更新啟動失敗會回滾。 |

`make verify-source`、`make test`、Go race、ShellCheck、JavaScript 語法檢查與官方 `JSConfigParser` 的八種圖示檢查通過。一般 Linux 隔離命名空間驗證雙向傳輸 RX 476 B、TX 564 B、Gateway、轉送原值 0 與 1、非本套件介面與路由保護。[操作方式](BUILD.md#隔離測試)

| 0003 發行檔與 SPK 內容 | SHA-256 |
| --- | --- |
| `SynoWG-r1000-DSM7.4-1.0.0-0003.spk` | `6b7ec5b4f3dc4c9f9186f57ca0380aaefd325bdfb4fd23a7368f3b76f75caaaa` |
| `SynoWG-install.sh` | `a159cd4dfab73a1c99ba211d3272d0944d3a216ac502e2a07243cf6bd614f6c1` |
| `ui/index.cgi` | `a561dc2fd86e28426a4d90559862d36f2b8d5dfc22ca922cadd9b3dfb24ff6a9` |
| `bin/synowg-app-priv` | `75d4fb8031a00275cd0591c187a2a45d5a957e8993d4fa96b4857e0086e2a8f1` |
| `bin/synowg` | `a88ac4b86f87ad68922bda8d4b811788118654a3fa78317a49c396d52df24be6` |

以匿名 HTTPS 從固定提交重新下載 0003 公開交付檔。單檔安裝器為 3,386,839 bytes，SPK 為 2,498,560 bytes。已驗證 Ed25519 簽章，核對清單及封裝內容。[診斷版固定提交](https://github.com/sudogeeker/synology-wireguard-r1000/tree/aa5ae4943b6252e8db76955920a0454131e9c02c)

## 歷史驗收範圍

以下為 0001 和 0002 的紀錄。0003 的 `wireguard.ko`、`wg` 及 `wg-quick` 與這兩版逐位元組相同。0003 更新了 CGI、權限檢查與管理程式，實際重跑的項目列在上節。

## 0002 桌面入口與原地升級

- 使用者回報 0001 在目標機型安裝、啟動及核心檢查成功，但主選單缺少圖示，管理頁出現 DSM 找不到頁面的訊息。實機上各目錄的權限尚無紀錄。
- 在隔離環境重現同一組症狀。舊版封存省略目錄項目，使用 `umask 077` 解壓後，套件帳戶可以啟動，`http` 無法讀取 `ui/config`。新版封存明列目錄為 `0755`，安裝器只在呼叫套件管理器時採用 `umask 022`，管理服務和暫存目錄沿用私有權限。
- `bash tests/desktop.sh artifacts/SynoWG-r1000-DSM7.4-1.0.0-0002.spk` 在隔離檔案系統以 UID 102 執行 DSM 7.4 官方 Toolkit 的 `JSConfigParser`。成功讀取管理員選單項目、八種尺寸官方圖示與 `/webman/3rdparty/SynoWG/index.cgi`。將 UI 目錄改為 `0700` 後，解析結果中該項目消失。
- `bash tests/qemu/suite.sh installer` 在重建的 90080 核心中用原始 0001 單檔安裝，再用 0002 更新。測試涵蓋更新失敗時恢復啟動、成功更新後管理服務 PID、授權程式、版本紀錄及加密隧道設定摘要一致。實際 HTTPS 回傳圖示 200 且內容一致，匿名請求收到 CGI 403，模擬管理員取得 SynoWG 頁面。套件管理、systemctl 和登入資料使用測試替身。
- 對已安裝的測試客體另行模擬 Web 路徑 404 及 HTTP 200 回傳 HTML 錯誤頁冒充圖示。安裝器分別回傳 `desktop=404` 與 `desktop=icon-error`，結束碼非零，既有管理服務持續執行。
- 已透過匿名 HTTPS 重新下載公開的 0002 安裝器（3,384,193 bytes）、SPK（2,498,560 bytes）、摘要清單和簽章。各檔案 HTTP 200，安裝器和清單通過 Ed25519 驗簽，安裝器及 SPK 與本機建置檔逐位元組相同。[固定版本](https://github.com/sudogeeker/synology-wireguard-r1000/tree/22318bb77cae71367dcfd5fb7652aa87c169bb01)
- 本版 SPK 和安裝器更新，helper 版本沿用 `1.0.0-0001`。下方 Linux、完整 QEMU 與六輪開機結果來自 0001，兩版的原生工具、核心模組、管理程式和 CGI 逐位元組相同。

## 0002 建置與來源

- Synology 官方 DSM 7.4 r1000 Toolkit 90074，GCC 12.2.0。`wireguard.ko` 1.0.20220627，`4.4.302+ SMP mod_unload`，srcversion `1DC467EAB90EA95663D913A`。`wg`、Linux `wg-quick` 1.0.20260223。管理工具及 CGI 使用 Go 1.26.12。
- `make verify-source` 核對固定摘要、兩個 WireGuard tag 的簽章、commit 和完整原始碼。Toolkit 核心配置與 90080 GPL 的 `synoconfigs/r1000` 逐位元組相同。檢查 ELF 架構、輸出符號、依賴及 userspace fallback 路徑。[版本與來源](BUILD.md)
- `make test`、`go vet`、Go race 測試、ShellCheck、JavaScript 語法及重複打包比對通過。檢查套件帳戶、七個腳本、授權文字、主選單註冊、圖示及封存權限。
- 核心和管理工具的受測提交為 `79511bd0640bf6943848172be0d26a669d7fc131`。該次 GitHub x86_64 輸出與 ARM64 開發機產出的七個檔案逐位元組相同。發行版隨後更新官方圖示、頁面圖片、測試與說明文件。核心、工具、helper、一次性授權指令和發行公鑰沿用相同位元組。[自動 CI](https://github.com/sudogeeker/synology-wireguard-r1000/actions/runs/51840325747) · [完整實驗室 CI](https://github.com/sudogeeker/synology-wireguard-r1000/actions/runs/51840332502)

| 發行檔案 | SHA-256 |
| --- | --- |
| `SynoWG-r1000-DSM7.4-1.0.0-0002.spk` | `b5a7ef4feff49590dc2bffb187fbe31ba276bc7db7b110b06c884eaf528d5e12` |
| `SynoWG-install.sh` | `da522a311ce00d2e5ccb1311e29d8e62bf40fce20c9b56a9596b9380f8e78f48` |
| `wireguard.ko` | `c6e40e63a39b5c948620e21a93853158d2c0fe8071e8aa2ac6a4138e0d615b34` |
| `synowg` | `fca879214f7238cd8d72bef886afddeb1498d549e77019f7f990b7bde5e464f1` |
| `authorize.sh` | `f725a13615f37eb3028237fc79f25c8c9e362c038b42d345c2881d1af4bdda46` |

## 單元與模擬測試

Go 測試涵蓋設定白名單、未知欄位及指令鉤子拒絕、金鑰隱藏、加密儲存和權限、路由與 DNS 衝突、握手時效、停用優先、重試、未完成交易復原、更新驗簽及版本限制。DSM 版本檔、套件控制器與登入會話使用測試資料。存取檢查使用官方 SDK 函式及合成的應用程式權限資料庫。

## Linux 原生核心

在 Debian 13 ARM64、Linux `6.12.121+deb13-cloud-arm64` 中執行 `make test-linux`。獨立 PID、mount 和 network namespace 內建立真實核心 Peer。一次量測 RX 476 B、TX 564 B。IPv4、IPv6、多介面、服務可達性、無握手、已握手但 TCP 不通、重複啟停、同名介面及路由保護、改名、MTU、AllowedIPs、路由與防火牆遺失復原均通過。

Gateway 驗證授權來源能經 NAT 存取 LAN、第二來源只到 NAS、共用 LAN 的多隧道保護及最後一條隧道清理。`ip_forward` 原值為 0 和 1 的兩種情境均保留。開發機介面、IPv4 和 IPv6 預設路由及規則、DNS、轉送值、boot ID 的前後摘要一致。

## Synology GPL 核心與 SPK

`make test-qemu` 用 QEMU 10.0.13、x86_64 GCC 12.4.0、Synology 7.4-90080 r1000 GPL 原始碼重建 `4.4.302+`。客體以實驗室金鑰簽署測試 initramfs。配置啟用 `CONFIG_MODULE_SIG`，未強制模組簽章。載入未簽署實驗模組時核心記錄 taint 警告。正式 DSM 的載入政策仍須核對。

- 核心先拒絕 `4.4.301+` 負向對照，隨後載入發行版 `wireguard.ko`，確認 `DEVTYPE=wireguard`、雙端握手和雙向 ping。實測一輪用戶端 RX 860 B、TX 1096 B，伺服器 RX 948 B、TX 860 B。`wg-quick` 重複啟停及三輪建立與刪除均通過。
- 發行腳本以 UID 103 執行，CGI 為 UID 102。驗證未授權只能查看說明、非管理員、失效登入、ACL 拒絕、非同源和含命令的匯入均遭拒絕。缺少依賴、模組拒載及啟用後啟動失敗均回傳錯誤並回滾。
- Chromium 真實操作三語畫面、NAS 端產生金鑰、匯入、多介面、Peer 編輯、清除 PSK、加密備份與還原、預覽、首次連線和自啟。確認狀態回應與日誌不含測試私鑰或 PSK。
- 辨識 `r1000nk`、版本變更復檢、DNS 延遲、網路復原、停止重試、120 秒未確認回滾、Gateway、相容簽署更新、舊版與未簽署更新拒絕、手動及失敗回滾、保留金鑰、清除和共用模組保護均通過。升級情境使用獨立的實驗室簽章金鑰。
- 另以 Synology 90080 GPL 重建的 iproute2 ss160111、iputils s20180629 和 iptables 1.8.3 測試雙向 IPv4／IPv6、NAT 和 LAN 存取。Gateway 回滾及停止後既有 FORWARD 規則仍存在。

## SSH 一次性初始化與六輪開機

`make test-e2e` 在隔離 TAP 網路連接 QEMU 的發行模組與 Linux 原生中繼及獨立用戶端。客體使用真實 Debian systemd 252、Dropbear、PAM sudo、低權限 lighttpd HTTPS 和 SPK CGI。`pkgctl-SynoWG.service`、認證 CGI 及 DSM 身分資料為替身。

1. 從 SSH 關閉開始。只在首次開機開放隔離客體 SSH，測試管理員以非 root 帳戶登入一次，經 sudo 執行發行指令。關閉 SSH，Chromium 透過 HTTPS 完成設定、測試、確認、自啟及登出。
2. 同一測試磁碟連續兩次無人登入冷啟。每次先清除中繼對該 Peer 的舊狀態，再驗證新握手和獨立 Peer 到客體服務的 HTTPS。每輪上傳與下載各 65,536 B，兩端 SHA-256 相同。終止 helper 主程序後驗證 systemd 復原。
3. GUI 關閉自啟再啟動，保留加密設定，沒有新握手或隧道服務。重開自啟並停用套件後再開機，保持停用。啟用套件後恢復服務，GUI 再次核對管理員登入、撤銷和清除。卸載後最後一次開機確認無特權入口。

## 0001 一行安裝及離線安裝器紀錄

2026-12-26 以未登入的 HTTPS 用戶端從公開倉庫的固定提交下載安裝器與簽章。HTTP 200，安裝器 3,366,545 bytes，SHA-256 為 `de7bafab9d6d63883643409d469787afcfda9a2e0697d9794204108d33fa13a3`。Ed25519 驗簽成功。與本機簽署的單檔和 GitHub Actions 的建置結果逐位元組相同。[公開安裝檔與來源](https://github.com/sudogeeker/synology-wireguard-r1000/tree/2c4f1c9ac51304e379b8160e4c29bc0d21e1038f) · [安裝器 CI](https://github.com/sudogeeker/synology-wireguard-r1000/actions/runs/51844389250)

隔離 QEMU 客體以 Synology Toolkit 的 `curl` 連線至客體 loopback 上的 HTTPS 測試站。測試從 README 取出指令，客體已是 root，省略 `sudo`、換成測試站位址並使用當次建置摘要，本次與公開檔案摘要相同。HTTP 404 和內容遭改動均在執行前停止，回傳失敗並清除暫存檔。從 `/tmp` 執行安裝與重跑皆成功，核心就緒，管理服務 PID 相同。此流程的 `synopkg` 和 `systemctl` 使用測試替身，實際 SSH 及 sudo 驗證見上節。

補充的單檔安裝測試於 2026-12-26 使用相同的發行 SPK 和 GPL 測試核心。執行 `bash tests/qemu/suite.sh installer` 前先以 `make lab-kernel` 準備環境。客體離線執行完整安裝檔，成功載入模組並回報 `module_ready=true`，重複執行仍為同一個管理服務且沒有自動建立隧道。損壞的 SPK 在安裝前遭拒，缺少依賴會移除本次新安裝的套件。竄改套件目錄的 helper 後重跑遭拒，既有受信任服務仍能工作。最後撤銷、移除與檢查暫存目錄均通過。此輪的 `synopkg` 和 `systemctl` 是測試替身。

## 待實機驗收

Synology 版 systemd 219 已核對命令介面及分開 enable、start 的失敗回滾。該版本作為 PID 1 的完整開機流程尚待驗證。0003 的正式 DSM 安裝、synoscgi 身分、匿名與非管理員拒絕、管理員首頁與狀態、實際握手及傳輸、重開機、官方手機用戶端、QuickConnect 和其他套件連線仍待實測。開發測試僅使用開發機與隔離測試環境。[實機操作與紀錄表](ACCEPTANCE.md)
