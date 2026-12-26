# 權限、網路與生命週期

## DSM 負責的部分

| 範圍 | 本專案做法 | 實驗室驗證邊界 |
| --- | --- | --- |
| 套件權限 | `conf/privilege` 的 `defaults.run-as` 固定為 `package`。七個套件腳本都使用套件帳戶。`conf/resource` 是空物件。 | 測試用低權限 UID 執行實際 SPK 腳本。使用者回報 0003 通過 CGI 非 root 檢查，實際帳戶待驗。 |
| 介面入口 | `INFO` 使用 `dsmuidir="ui"`，`dsmappname` 與 `dsmapplaunchname` 指向 `org.sudogeeker.SynoWG`。`.url` 註冊同站的 `/webman/3rdparty/SynoWG/index.cgi`，`allUsers=false`。 | 在隔離目錄以低權限執行 DSM 7.4 SDK 的 `JSConfigParser`，檢查選單、CGI 和八種圖示。使用者回報 DS723+ 更新至 0004 後登入可開啟管理頁。0006 仍待實機驗收。 |
| 使用者認證 | 每個 CGI 請求使用 DSM `/usr/syno/synoman/webman/modules/authenticate.cgi`，再核對 `administrators` 與應用程式權限。 | 實驗室使用測試登入者、合成的權限資料及官方 7.4 SDK 讀取函式。正式 DSM 工作階段、Cookie、ACL 註冊及不同登入來源待驗。 |
| 啟停 | 套件中心呼叫 `start-stop-status`。應用狀態包含當次開機 ID。管理工具另外查詢 `pkgctl-SynoWG.service` 與套件實體是否存在。 | 套件啟停腳本為實際發行版本。實驗室分別使用 systemctl 替身和 Debian systemd 搭配模擬套件單元。正式 DSM 的 unit 名稱、狀態、順序與停機期限待驗。 |

Synology 的正式規範要求低權限套件並提供資源工作者。已查閱的公開文件描述了檔案連結、服務單元、Web 設定等機制。沒有找到可讓普通第三方套件直接載入任意核心模組、建立 WireGuard 介面並管理整組網路規則的正式工作者。因此 SPK 只安裝低權限應用程式。額外的管理工具由 NAS 管理員另行授權，和 DSM 套件權限審核分開處理。

- 套件權限及資源生命周期。[DSM 7 變更](https://help.synology.com/developer-guide/breaking_changes.html) · [Privilege Config](https://help.synology.com/developer-guide/privilege/privilege_config.html) · [Resource](https://help.synology.com/developer-guide/resource_acquisition/resources.html) · [Systemd User Unit](https://help.synology.com/developer-guide/resource_acquisition/systemd_user_unit.html)
- 啟停與套件環境。[Scripts](https://help.synology.com/developer-guide/synology_package/scripts.html) · [Script Environment Variables](https://help.synology.com/developer-guide/synology_package/script_env_var.html)
- 桌面與會話。[Desktop Application](https://help.synology.com/developer-guide/integrate_dsm/desktopapp.html) · [Application Config](https://help.synology.com/developer-guide/integrate_dsm/config.html) · [Application Authentication](https://help.synology.com/developer-guide/integrate_dsm/web_authentication.html)

`allUsers=false` 控制桌面選單的管理員可見性。`authenticate.cgi` 提供已登入的帳戶名稱。[權限查詢程式](../tools/synowg-app-priv.c) 透過系統帳戶資料庫核對 `administrators` 群組與 DSM SDK 定義的 GID，然後用官方 7.4 toolkit 中 `synosdk/appprivilege.h` 的 `SLIBAppPrivRuleListByApp` 查詢固定應用程式名稱。只有成功查詢且此應用完全沒有規則時，使用預設的僅管理員政策。有規則時，`SLIBAppPrivUidPrivGet` 依登入者 UID、所有群組和來源 IP 判定權限。即使 DSM 授予普通使用者應用程式權限，仍須符合管理員條件。資料庫無法讀取、帳戶或群組不明、SDK 載入或查詢失敗都會拒絕。發行程式只查詢，權限由 DSM 管理。

## DSM 驗證碼與首頁

0003 的實機觀察為 `cgi_enter=1`、`dsm_exit=7`。DSM 公開文件描述了 `authenticate.cgi` 介面，沒有提供完整退出碼對照。同版本 DSM 上有其他套件在瀏覽器補送 `SynoToken` 後恢復的案例。[Synology 驗證介面](https://help.synology.com/developer-guide/integrate_dsm/web_authentication.html) · [同版 DSM 案例](https://github.com/jkijewski/denon-synology-vtuner/issues/4)

首次 GET 帶 Cookie、未帶驗證標頭，且 DSM 驗證回傳 7 時，CGI 僅提供無設定、無操作資料和無授權指令的固定登入引導。頁面內嵌的 JavaScript 和 CSS 由 CSP 的 SHA-256 限定。匿名且無 Cookie 的請求直接被拒絕。登入引導沒有管理權限。

瀏覽器向同源的 `/webman/login.cgi?enable_syno_token=yes` 取得該次 DSM 登入的驗證碼，將它保存在記憶體，透過 `X-SYNO-TOKEN` 送至同源的首頁資料 GET 及後續 POST。拒絕重新導向，避免把驗證碼帶往其他目的地。再次登入的敏感操作在送出前重新取得驗證碼。DSM 拒絕已帶碼的請求時，頁面清除管理狀態並要求重新登入。瀏覽器 URL、持久儲存、診斷及管理狀態都不含驗證碼。

CGI 與 helper 分別以受限環境執行 `authenticate.cgi`，只在本機子程序的環境內組合 URL 編碼後的 `QUERY_STRING=SynoToken=…`。驗證碼長度及字元受限，丟棄瀏覽器的原始查詢字串。每次 DSM 驗證必須成功回傳有效帳戶，再通過管理員及應用程式權限檢查。瀏覽器取得驗證碼的端點仍需目標 DSM 驗收。

## 管理頁本機診斷

測試版的診斷由管理員在本機明確啟動，最長 90 秒。觀察器以 root 持有的程式執行，使用獨立的 Unix socket `/run/synowg-web-check.sock`。CGI 核對觀察器 UID 為 0。觀察器用 `SO_PEERCRED` 核對來源，只接受 root、system、http 或 SynoWG 帳戶，並比對 `/proc/<pid>/exe` 與已安裝 CGI 的檔案身分。此清單只適用於傳送診斷事件，root 執行 CGI 仍會被拒絕。管理服務另行核對自己的呼叫端及 DSM 權限。

事件長度固定三個位元組，包含一個階段代碼與一個帶正負號的 16 位元數值。顯示文字來自觀察器內建清單。驗證程式的錯誤輸出直接丟棄，帳戶、網址、位址、Cookie、請求、金鑰及原始錯誤都不進入診斷資料。這些事件只供本機終端機查看，無持久日誌、網路監聽埠或管理動作。觀察器正常結束、逾時或接到 INT、TERM、HUP 時會關閉並移除 socket。各事件之間不傳遞身分識別資訊，請逐一測試。[結果代碼](INSTALL.md#管理頁診斷)

## 管理員額外授權的部分

首次從可信任發行附件驗證專案公鑰、簽章和摘要，並比對授權指令。GitHub Actions 的建置流程只需要讀取倉庫，發行私鑰留在簽署端。管理員確認後，指令將套件中的 helper 複製到 root 私有目錄，再做位元組摘要驗證。通過驗證的 helper 內嵌由官方工具鏈編譯的原生資產。它會將自身及資產安裝到 root 管理的獨立路徑。程式會拒絕非 root 持有、其他帳戶可寫或含符號連結的安裝父目錄。

| 路徑 | 作用 |
| --- | --- |
| `/usr/local/libexec/synowg/anchor` | 首次授權的監督程式，負責 worker 啟動、簽署更新切換與撤銷。 |
| `/usr/local/libexec/synowg/<版本>/` | 已核對的 `synowg`、`synowg-app-priv`、`wg`、`wg-quick` 及 `wireguard.ko`。`current` 指向所選版本。 |
| `/usr/local/libexec/synowg/versions.json` | 目前版本、最高已接受版本、待切換版本及這一次授權的識別碼。 |
| `/usr/local/bin/synowg` | 受 root 管理的 CLI 連結。 |
| `/usr/local/etc/synowg/` | `0700`，內含 `0600` 的 `master.key`、每介面 `.sealed`、本機加密備份和事件日誌。 |
| `/etc/systemd/system/synowg-helper.service` | 本機管理服務，使用 `Restart=on-failure`，開機後按套件狀態和隧道選擇恢復。 |
| `/run/synowg/local.sock` | Unix domain socket。所有請求先驗證核心提供的呼叫者身分。 |
| `/run/synowg/private/` | `0700`，保存本次開機的鎖、模組載入識別及介面資源紀錄。 |
| `/etc/systemd/system/multi-user.target.wants/synowg-helper.service` | systemd 建立的自啟連結。撤銷前會先驗證指向本套件的服務，撤銷後檢查已移除。 |

授權不會建立 SSH 服務、管理 TCP 埠、sudoers 規則、Web root 程序或套件帳戶的 root 權限。僅 WireGuard 自身依標準協定使用 UDP。管理工具不向遠端控制平台報到。

## 每次操作的授權與驗證

1. DSM 以套件或 Web 帳戶執行 `index.cgi`。CGI 會拒絕以 root 執行。管理頁初始化資料和管理操作都需通過登入驗證。所有操作使用同來源 POST、自訂 `X-SynoWG: 1` 標頭、固定內容格式和長度上限。回應設有 CSP 與 `Cache-Control: no-store`。
2. CGI 透過本機 socket 呼叫 helper。連線雙方都以 `SO_PEERCRED` 核對對端。通訊端檔案允許 DSM Web 與套件帳戶連線，伺服器在讀請求前先拒絕其他一般 UID。root CLI 直接以本機 UID 驗證。一般使用者即使知道路徑也無法自行宣稱為管理員。
3. 非 root 操作須來自 `http` 或 `SynoWG`。helper 以該低權限 UID 再呼叫 DSM 認證程序，並用自己受 root 管理的權限查詢程式再次核對群組與應用政策。唯一的無會話例外是套件 UID 的固定啟停通知，啟動仍須由 DSM 的系統服務狀態證實。
4. 備份、還原、刪除、更新及撤銷要求同一位管理員在五分鐘內用另一個有效 DSM 登入再次執行相同操作。待核准資料只保留會話識別摘要、操作指紋與期限，操作綁定設定修訂識別碼或更新檔摘要。DSM 負責密碼與 MFA。此處檢查同一帳戶兩個相異的有效登入 ID，密碼或第二因子的實際驗證時間仍取決於 DSM。
5. 單一 worker 鎖與請求互斥鎖序列化管理操作。排隊請求取得鎖後重新檢查會話。GUI 在開啟編輯器時保留當時的設定修訂識別碼，若另一位管理員先儲存，後送的舊版本會被拒絕。固定型別的動作、介面名稱、區段、金鑰格式、網段、換埠分鐘數、服務測試目標與路由票據都由 helper 重新核對。動態參數透過獨立 argv 或標準輸入傳入固定程式。外部設定不經 shell，也不直接交給 `wg-quick`。
6. 配置與備份使用 Go 標準庫 AES-GCM 和隨機 nonce，綁定介面名稱。同一檔案保存已套用設定、草稿、自啟選擇、換埠分鐘數及最近八個手動備份。檔案透過同目錄暫存、fsync 及 rename 更新。主金鑰遺失且仍有現存密文時停止讀取。系統 root 具備讀取主金鑰的權限。
7. 狀態只讀取核心的公鑰、Peer、UDP 監聽埠、最近握手與收發量。CLI 一般匯出省略私鑰和 PSK。事件只記 UTC 時間、介面、動作和結果，不記設定列、命令輸出、Cookie 或金鑰。日誌達 128 KiB 後保留前一份，介面顯示目前檔案最近 100 行。

## 啟動、失敗與復原

- 管理服務採 systemd `Type=simple`。套件和網路尚未就緒時，由服務內部非同步檢查。每五秒核對套件狀態、DSM 身分、握手逾時換埠及待恢復的介面。個別失敗使用 5、10、20、40、80、160、300 秒退避，上限五分鐘。停用、斷線和套件停止會取消相應重試。
- 平台檢查讀取 `/etc.defaults/synoinfo.conf`、`/etc.defaults/VERSION`、`uname -m` 和運行核心版本。允許 DS723+ 的 `r1000`、DSM 7.4 系列 build 90074 起及 `x86_64 4.4.302+`。任何修訂號變更會重新檢查。模組核對 ELF、內嵌位元組、版本及 vermagic，按需載入 `ipv6`、`udp_tunnel`、`ip6_udp_tunnel`。核心必須接受模組，且臨時原生介面必須通過 `wg` 查詢。已載入時還會比對 sysfs 所示版本、`srcversion` 和本版的載入識別參數。
- 開機只選取本次授權內已驗證且明確開啟自啟的設定。核對可用空間、加密設定和介面歸屬。服務內部重啟時可依本次開機的紀錄回收未完成的變更，或恢復先前已啟動的隧道。恢復以最近一次套用的設定為準。
- 短期票據連結路由預覽及套用，套用即生效。初次啟用自啟會核對原生介面及實際近期握手。最近 180 秒內的握手顯示「近期」，從未握手及過期各自顯示。選用的服務測試綁定指定介面並核對目標 Peer。成功結果的顯示有效期為 120 秒。
- 有啟用「自動換埠」時，管理服務依介面查詢 `latest-handshakes`。任一 Peer 達到指定期限後，再核對裝置類型、介面索引與隨機別名，執行固定的 `wg set IFACE listen-port 0`。同一個受保護的執行期紀錄保存首次檢查與最近換埠時間。服務重啟沿用目前介面的冷卻期。參數只接受 0 至 65535 的整數分鐘，0 表示關閉。
- 每次以隨機暫名排他建立並核對核心類型、ifindex、別名和 `wg` 回應，寫入已驗證的裝置設定後才改為正式名稱。刪除透過 rtnetlink 指定已驗證的 ifindex。若名稱已被其他裝置使用，只對能再次核實索引與隨機別名的原裝置清理。Linux 在移除裝置時清除其相依路由。每 30 秒檢查管理的 MTU、位址、Peer 與 AllowedIPs、路由、轉送及防火牆規則，確認缺失時才進行復原。單純沒有流量不會觸發重建。
- 初始化、版本切換和撤銷使用 root 管理目錄上的獨佔鎖。簽署的相容版本先在獨立目錄展開。新版 worker 必須完成檢查並收到監督程式的啟用確認，才會處理請求。普通 SPK 更新與這次授權分開。

## 路由和防火牆

套用前檢查全部路由表，拒絕與其他介面或網路重疊的候選目的，也會檢查 DSM 的 `/etc/resolv.conf`。對端名稱由原生工具解析，在介面上線前檢查核心選定的實際 Endpoint，避免把連線送入自己的隧道。位址使用 `noprefixroute`，只為指定 AllowedIPs 排他新增路由。`Table = off` 會抑制自動路由。套件保留 DSM 預設閘道、DNS 和全機 IP forwarding 值。

r1000 核心沒有 `xt_comment`。每個隧道採用帶隨機識別碼的 `SWF…` 過濾鏈及選用的 `SWN…` NAT 鏈。Endpoint 只阻擋以該介面為入口或出口的轉送。NAS 本機進出的流量由 DSM 現有 INPUT 與 OUTPUT 政策決定。Gateway 僅允許指定的來源、LAN 網段、出口介面及對應回程。NAT 依明確選擇套用。

Gateway 需要時只寫入 `net.ipv4.conf.<介面>.forwarding`。若 LAN 原本關閉轉送，啟用前會先建立共用的 `SWL…` 鏈。從該 LAN 進入、沒有命中授權回程的轉送封包仍會被阻擋，避免連帶開通 LAN 到其他出口的路徑。原本已啟用轉送的 LAN 沿用既有政策。最後一條共用隧道移除時核對 LAN 名稱、ifindex、原值及當時的全機狀態後才恢復。套件只刪除紀錄中的精確規則。遇到額外規則時保留該鏈並報錯。全機 `net.ipv4.ip_forward` 和其他服務的規則均不由本程式重設。

手動執行的 `wg-quick` 另用 `/run/synowg-quick` 目錄鎖及各自的介面紀錄，共用同樣的 Endpoint 防火牆與程式碼。管理員必須先關閉手動介面才能撤銷管理工具。

撤銷時，只有本次載入識別相符、沒有使用介面且引用計數為零的模組才能卸載。模組修補讓所有命名空間的介面持有核心引用。共用依賴和由其他來源載入的模組由原管理者負責。故障時不會切換到使用者態實作。
