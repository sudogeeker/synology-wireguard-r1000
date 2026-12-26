# SynoWG 1.0.0-0005 測試報告

2026-12-26，臺北時間。目標為 DS723+、r1000、DSM 7.4.1-90080 Update 2。**0005 通過以下隔離測試，DS723+ 實機待驗。** 發行檔 `COMMIT` 記錄原始碼提交，`SHA256SUMS.sig` 可用專案發行公鑰核對。

## 使用者提供的 0004 實機結果

使用者回報原授權服務已驗簽並更新至 0004，`preflight=ok`，登入 DSM 後能開啟管理頁。回報範圍為核心預檢與畫面開啟。隧道、獨立用戶端、實機重啟及 0005 更新列入[實機驗收清單](ACCEPTANCE.md)。

## 0005 建置、命名空間與模擬測試

| 環境 | 驗證結果 |
| --- | --- |
| 官方 r1000 Toolkit 90074 | 從固定來源重建 `wireguard.ko`、`wg` 和 `wg-quick`。三項 SHA-256 與 0004 相同。`make verify-source` 核對上游簽署標籤，`make test package` 的原生符號、重複封裝、管理工具更新簽章、權限及套件腳本檢查通過。 |
| DSM SDK 與測試檔案系統 | 用低權限 UID 呼叫 `JSConfigParser`，管理員選單、CGI 及八種尺寸的官方圖示均可讀。 |
| Go、Shell 與 JavaScript | Go 單元測試、race、vet、ShellCheck 及語法檢查通過。設定測試涵蓋省略、明寫空值、註解、埠 0、非空錯誤值、重複欄位、錯置欄位與未知命令。 |
| Chromium 模擬資料 | 三種語言各檢查 17 種視窗寬度，從 320 至 1440 像素。輔助檢查包含編輯中輪詢保留輸入、Keepalive、測試目標、檔名帶入及 Gateway 表單。 |
| Linux 6.12.121 ARM64 獨立 netns | 原生 IPv4 雙向流量 RX 476 B、TX 564 B。第二條 IPv6 隧道同時留空 Endpoint 與 ListenPort，另一端主動發起，驗證近期握手及雙向計數。驗證無握手與 TCP 服務不可達的區別、路由復原、同名資源保護、重複啟停、金鑰權限、Gateway/NAT、轉送初值 0 和 1。 |

[設定測試](../internal/synowg/config_test.go) · [隔離 Linux 測試](../internal/synowg/linux_test.go) · [重建方式](BUILD.md)

## 0005 隔離客體與瀏覽器

QEMU 執行從 Synology GPL 90080 原始碼重建的 x86_64 `4.4.302+` 核心，載入本版 SPK 的原生模組。Chromium 156 透過測試橋接呼叫套件 CGI。DSM 登入、套件中心與應用程式規則由實驗室模擬，ACL 查詢使用官方 SDK。核心握手與網路傳輸使用實際 WireGuard。

- 由 GUI 建立 `wg0`、複製公鑰片段、加入對端，同時留空 Endpoint 和監聽埠。連線時從 AllowedIPs 選擇測試目標並預覽路由。頁面顯示「尚未握手」，確認按鈕停用。客體核對 UDP 埠與 `wg show wg0 listen-port` 一致，起初遠端位址為 `(none)`。獨立命名空間的 Peer 主動送出兩次 ping，兩次均收到回應。測試服務及確認成功後重新編輯，兩個設定欄仍空白。
- 切回指定 Endpoint 後完成重連、握手、服務測試、確認與啟用自啟。實測中繼後的獨立 Peer 可達客體 HTTP 服務。匯入帶空欄及 PSK 的第二條隧道，測試新增、清空、刪除對端與清除 PSK。去密匯出略過空欄、私鑰及 PSK。帶命令的匯入遭拒。另驗證草稿、二次登入、加密備份與還原、回滾、刪除、診斷、事件及會話過期。
- 核心拒絕版本不符模組，缺依賴與授權啟動失敗均回滾。驗證延遲 DNS、網路重連、介面消失復原、停止重試、模擬 DSM 版本異動、Gateway 指定範圍及 NAT，並等候實際 120 秒驗證未確認變更自動回復。

[桌面實測畫面](images/connected.png) · [手機尺寸](images/mobile.png) · [GUI 測試](../tests/browser/guest.cjs) · [隔離客體](../tests/qemu/lifecycle.sh)

## 0005 一行安裝與升級

無網卡的獨立客體以 HTTPS loopback 供應本次單檔安裝器。使用 README 原指令，僅以實驗室來源和對應摘要替換下載參數，客體本身已是 root。nginx 透過 SCGI 執行實際 CGI。

- 完成全新安裝及重複執行。HTTP 404、下載內容遭改、SPK 損壞、模組依賴缺失與套件程式變動的拒絕或清理均通過。
- 從固定的 0001 安裝器依序升級至 0002、0003、0004，再以 `--upgrade-helper` 更新至 0005。SPK 與管理工具皆為 0005，核心預檢成功，上一版為 0004。原監督程序 PID、啟動程式摘要、授權識別與加密設定摘要一致。重跑會保留現有版本並清除暫存檔。
- 已登入測試管理員可讀取首頁與狀態。匿名、一般帳戶、會話過期、應用程式權限拒絕、錯誤驗證碼、跨站與 root CGI 均遭拒絕。測試記錄未含測試帳戶、Cookie、驗證碼及金鑰。[安裝器驗收](../tests/qemu/installer.sh)
- 另在拋棄式信任根上測試相容更新。驗證二次登入、未驗證與過舊版本拒絕、啟動失敗自動回復、手動回復、重播拒絕、權限邊界及保留加密設定的撤銷流程。[更新與撤銷](../tests/qemu/upgrade.sh)

| 0005 發行檔與 SPK 內容 | SHA-256 |
| --- | --- |
| `SynoWG-install.sh` | `189b2f05d68d05c27fa4666f16e6d47eeaeab8116cba85246702556addb8f5cc` |
| `SynoWG-r1000-DSM7.4-1.0.0-0005.spk` | `44c030f322cd6abace47975c37162ba5f4924a6112416f45cc8578dc626381c1` |
| `ui/index.cgi` | `28dd66468fbe83a31d63d47acff66802852b8b569f3a1e74a558b9f5e5cced44` |
| `bin/synowg-app-priv` | `75d4fb8031a00275cd0591c187a2a45d5a957e8993d4fa96b4857e0086e2a8f1` |
| `bin/synowg` | `8e5838513ef418d9be5601edf3dd7c1215aeef22bd5f5c4d4533b3732bc723f5` |
| `wireguard.ko` | `c6e40e63a39b5c948620e21a93853158d2c0fe8071e8aa2ac6a4138e0d615b34` |

## 0005 公開檔案與開機驗證

固定提交下的九項交付檔、清單及簽章都已從公開 HTTPS 取回，逐項比對 SHA-256 及 Ed25519 簽章。安裝器為 3,403,276 bytes，SPK 為 2,508,800 bytes。已核對原始碼封存內的 115 份專案檔案及兩份 WireGuard 原始碼封存。使用已驗證的原生編譯輸入重建 CLI、CGI 並打包，八項輸出逐位元組相符。[固定交付檔](https://github.com/sudogeeker/synology-wireguard-r1000/tree/f99ee49239204e791bb37f8951f9149ae0038bd9) · [發行原始碼](https://github.com/sudogeeker/synology-wireguard-r1000/tree/5820092b7ee0b359ab4b6659812a0bee2357c9ab)

GUI 明確開啟自啟後，使用同一隔離磁碟連續兩次開機。兩次均於管理員操作前由獨立 Peer 驗證握手、雙向傳輸與 NAS 測試服務。第二次以 GUI 關閉自啟，現有介面維持啟動，再次開機時確認隧道停用。此組使用測試服務單元與模擬套件生命週期。

## 使用者提供的 0003 實機結果

使用者從 0002 更新至 0003，安裝器核對過更新前後的 CGI、SDK 權限程式和套件內管理程式摘要。桌面連結及 http 讀取檢查成功，匿名圖示 200，匿名 CGI 403。已登入的管理員開啟 SynoWG 後，短時觀察器依序回報 `cgi_enter=1`、`dsm_exit=7`。這證實請求進入 CGI，通過有效 UID 與必要環境檢查後，DSM `authenticate.cgi` 回傳 7。該次流程在判斷管理員群組與應用程式規則之前結束。

0003 缺少 `SynoToken` 傳遞。同版 DSM 的其他專案回報補送後恢復，官方文件未公開退出碼 7 的唯一原因。0004 會讓瀏覽器取得驗證碼，CGI 和 helper 使用相同的受限欄位各自重新驗證。匿名探測、登入引導、已驗證的首頁資料與授權服務回覆分別記錄。[DSM 驗證文件](https://help.synology.com/developer-guide/integrate_dsm/web_authentication.html) · [相同 DSM 版本案例](https://github.com/jkijewski/denon-synology-vtuner/issues/4) · [權限流程](SECURITY.md#dsm-驗證碼與首頁)

## 0004 建置及一般 Linux 驗證

- 以官方 r1000 Toolkit 90074 重建模組和工具，`make verify-source` 核對兩個上游簽署 tag 和原始碼。`make test package`、Go race、ShellCheck、JavaScript 語法、套件啟停及重複封裝比對通過。簽署更新標頭通過 Ed25519 驗證。正式發行檔的核心模組及兩支 WireGuard 工具與 0003 逐位元組一致。
- 在獨立檔案系統用官方 7.4 SDK 的 `JSConfigParser` 以 UID 102 讀取套件入口及八種圖示。限制測試副本的目錄權限後，選單項目如預期消失。
- Linux 6.12.121 ARM64 的獨立網路命名空間完成原生 Peer 雙向傳輸，RX 476 B、TX 564 B。既有同名介面及路由保護、握手失敗、有效握手但服務不可達、試用回滾、多介面、IPv4/IPv6、Gateway/NAT、轉送原值 0 和 1、私鑰與資料去密檢查通過。[Linux 測試](../tests/linux.sh)

## 0004 隔離客體與瀏覽器

測試核心為 Synology 公開 GPL 90080 原始碼重建的 x86_64 `4.4.302+`。客體載入本次建置的 `wireguard.ko`。登入、套件中心、DSM 服務單元和 ACL 資料為測試替身，權限讀取使用官方 SDK 函式。登入替身要求每個帳戶對應的合成驗證碼，並核對本機 CGI 子程序收到的標頭和 URL 編碼查詢。全部測試只使用開發機及隔離客體。

- 以原始 0001 安裝器開始，透過 0002 及 0003 重建回報的組合。在無網卡 QEMU 客體使用 nginx 1.22.1、HTTPS、SCGI 和共用的 403/404 錯誤頁，0003 搭配 0001 helper 先重現 `dsm_exit=7`。同一客體用單檔安裝器 `--repair` 更新至 0004 後，驗證 `cgi_enter=1`、`challenge=7`、`home=200`、`status=200`。受管程式已切換至 0004，原監督程式 PID、授權識別、監督程式摘要及加密設定摘要相符。重跑跳過 SPK 與 worker 安裝，版本紀錄一致。[原地更新](../tests/qemu/installer.sh) · [SCGI 轉送](../tests/qemu/scgi/main.go)
- 相同 nginx 客體確認缺少、格式錯誤、與登入不符的驗證碼都無法取得管理資料。測試了會話失效、群組非管理員、ACL 查詢錯誤、明確拒絕與跨站狀態請求。短時診斷可區分失敗階段，未輸出測試會話、帳戶、登入驗證碼、來源位址或原始錯誤。核對根權限 CGI 拒絕、同時啟動第二個觀察器拒絕和信號清理均通過。
- Chromium 與客體內低權限 HTTPS 服務執行 `tests/qemu/suite.sh interop`。匿名、非管理員、明確拒絕和取不到驗證碼時均無管理狀態請求。五輪成功開啟頁面都驗證了同源登入、帶碼的首頁資料及狀態查詢。瀏覽器網址、DOM、Cookie 與 Web Storage 未見合成驗證碼。第二次登入輪替驗證碼，未受信任的更新遭拒，登出後清空管理畫面。[瀏覽器測試](../tests/browser/online.cjs)
- 隔離客體使用 Debian systemd 252，六輪開機依序為全新安裝、兩次無人登入重啟、停用自啟、套件停用和移除後重啟。一次 SSH 授權後關閉 SSH，再由 GUI 建立、連線、測試及啟用自啟。獨立 Linux WireGuard 用戶端經中繼驗證 HTTPS 雙向資料，六組上下載各 65,536 B，SHA-256 均符合。兩次重啟都在登入前驗證可達。停用自啟、套件停用及移除後重啟都沒有新握手或隧道服務。客體的管理服務異常恢復通過。[跨核心驗收](../tests/e2e/run.sh)
- 測試前後比對開發機介面、IPv4 與 IPv6 預設路由、策略規則、轉送值、DNS 和開機識別碼，九項一致。

| 0004 發行檔與 SPK 內容 | SHA-256 |
| --- | --- |
| `SynoWG-install.sh` | `70054e33a16ec3da262caf8e23ebf3d3441a2a1a1394b7dcf26566b1ea5627d4` |
| `SynoWG-r1000-DSM7.4-1.0.0-0004.spk` | `7ba01e1681465271ea1bcde071ea7c474449193805a6b2763b6f8aef072b43b2` |
| `ui/index.cgi` | `088366e50a68967b0e6cdee11e423e0ac7c0d65b7d85c631dad77a2f9b95da8d` |
| `bin/synowg-app-priv` | `75d4fb8031a00275cd0591c187a2a45d5a957e8993d4fa96b4857e0086e2a8f1` |
| `bin/synowg` | `6214d9b603c983fb7dd1a4b403fd1e1d61925c809a301a83d8d884c8111a081e` |
| `wireguard.ko` | `c6e40e63a39b5c948620e21a93853158d2c0fe8071e8aa2ac6a4138e0d615b34` |

以匿名 HTTPS 從固定提交取回 0004 的九項交付檔、清單及簽章。單檔安裝器為 3,402,837 bytes，SPK 為 2,508,800 bytes。已核對 Ed25519 簽章、全部 SHA-256 與本機建置檔，並確認單檔安裝器可重組完全相同的已簽署 .swu。[0004 固定提交](https://github.com/sudogeeker/synology-wireguard-r1000/tree/950f98863427af6d1c648a41d0423fa83575bda7)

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

Synology 版 systemd 219 已核對命令介面及分開 enable、start 的失敗回滾。該版本作為 PID 1 的完整開機流程尚待驗證。0005 的正式 DSM 升級與安裝、synoscgi 身分、匿名與非管理員拒絕、管理員首頁與狀態、實際握手及傳輸、重開機、官方手機用戶端、QuickConnect 和其他套件連線仍待實測。開發測試僅使用開發機與隔離測試環境。[實機操作與紀錄表](ACCEPTANCE.md)
