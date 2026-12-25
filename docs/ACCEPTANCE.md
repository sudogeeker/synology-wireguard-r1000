# DS723+ 實機驗收清單

**0004 待實機驗收。** 使用可復原的獨立 DS723+ 測試機、隔離 LAN、專用 WireGuard 中繼伺服器和另一台安裝官方 WireGuard Client 的裝置。這份清單只適用於測試設備。保留實體主控或獨立管理網路，所有重新開機都只針對測試 NAS。

## 測試環境與紀錄

填入下表並保存不含秘密的截圖或文字。每個步驟使用 UTC 時間或註明時區。測試資料應只含實驗室位址和公鑰，不記錄登入 Cookie、SynoToken、sudo 密碼、私鑰、PSK、未遮罩的設定、`wg showconf` 或 `wg show all dump`。

| 資料 | 實機紀錄 |
| --- | --- |
| 測試 NAS 資產編號、機型、CPU、DSM 完整版本 | 待填 |
| 核心、平台、`unique`、套件與 helper 版本 | 待填 |
| 版號、`COMMIT`、發行簽章和 SPK SHA-256 | 待填 |
| 測試 LAN 1、DNS、預設閘道及其他已啟用套件 | 待填 |
| 獨立中繼平台、WireGuard 版本、對端系統與官方用戶端版本 | 待填 |
| NAS 測試服務、可信憑證與實際 TCP 連接埠 | 待填 |
| 測試負責人、日期、通過或失敗以及追蹤編號 | 待填 |

拓撲採用伺服器 `10.77.0.1`、NAS `10.77.0.2`、獨立用戶端 `10.77.0.3`。兩個 Peer 各自連向中繼伺服器。中繼只允許測試來源、目的與回程。範例中的 Endpoint 改為實驗室的 DNS 名稱。NAS 的 AllowedIPs 包含伺服器與授權用戶端兩個 `/32`。先選定一個透過隧道可達的 NAS 服務，並讓測試用戶端僅經 WireGuard 存取 `10.77.0.2`。[NAS](examples/nas.conf.example) · [伺服器](examples/server.conf.example) · [用戶端](examples/client.conf.example)

## 管理頁診斷驗收

此輪從已有 0003 套件和 0001 helper 的測試快照開始。記錄 DSM 版號、SPK 版本與既有 helper 版本。使用測試帳戶逐個開啟同站入口 `/webman/3rdparty/SynoWG/index.cgi`。僅記錄身分類別、實際 HTTP 狀態、畫面是否正確與固定階段碼。請勿擷取完整請求、回應、HAR、帳戶名稱或位址。[0004 修復步驟](INSTALL.md#0004-管理頁修復)

- [ ] 每輪關閉其他 SynoWG 分頁，執行相同診斷指令一次。首次核對 0003 三項摘要，確認更新後 SPK 與 helper 皆為 0004，原授權和設定保留。後續重跑應直接開始觀察。
- [ ] 匿名視窗開啟直達網址，確認無法取得管理頁或設定。若只得到通用頁面，將 CGI 的執行情況標為未驗證，另記本機觀察結果。
- [ ] 以已登入的普通帳戶開啟直達網址，確認無法讀取管理頁和狀態。另以逾期會話測試。若 DSM 在 CGI 前攔截，保留實際 HTTP 狀態及觀察逾時結果。
- [ ] 已登入的管理員從主選單及套件中心各測一輪。在瀏覽器網路面板核對首頁 GET 為 200 且有 SynoWG 畫面，應用程式隨後的 status POST 為 200，查看狀態確實來自已安裝的管理服務。對照本機的 `cgi_enter=1`、`home=200`、`status=200`。若有 `challenge=7`，確認瀏覽器透過同源 DSM 取得驗證碼並成功取得首頁資料。僅取得引導頁時仍列為未通過。
- [ ] 測試中斷或逾時，確認 `/run/synowg-web-check.sock` 已移除。確認 `synowg logs` 沒有新增請求資料。若無法完成管理員驗收，只回報失敗階段和數值，保留 DSM 的既有權限與 Web 設定。

## 一行安裝

- [ ] 在全新的測試 NAS 由管理員 SSH 登入，從家目錄貼上 [README 的單行指令](../README.md#一鍵安裝)。確認只出現 DSM 本機的 sudo 授權，整個流程從 GitHub 匿名下載到完成核心檢查，無須傳檔、切換目錄或另行初始化。
- [ ] 核對 `active=true module_ready=true`，主選單可開啟 SynoWG，尚無隧道。再次執行同一行，確認套件與管理服務只有一份，下載暫存檔已清除。關閉 SSH，繼續主流程的 GUI 建立隧道步驟。
- [ ] 另以已安裝 1.0.0-0001 的測試機執行一行更新。確認套件與管理工具版本升到 1.0.0-0004，既有隧道公鑰和設定保留。記錄安裝器的 `desktop`、`http_access`、`menu_cache`、`icon` 和 `cgi` 結果。
- [ ] 重新載入管理員的 DSM 桌面，從主選單搜尋 SynoWG，確認官方圖示、套件中心「開啟」及直達路徑 `/webman/3rdparty/SynoWG/index.cgi`。另以未登入及一般使用者核對管理頁拒絕存取。

## 套件中心安裝與共用主流程

- [ ] SSH 關閉。記錄 DSM 控制台的網路狀態、LAN 管理、DNS 解析、其他套件和允許範圍內的 QuickConnect 基準。若實驗網沒有 QuickConnect 連線條件，此項單列未測。
- [ ] 從獨立可信任的交付管道核對發行公鑰指紋、簽章、摘要與初始化指令。在套件中心手動安裝及啟動 SPK。確認主選單和套件中心「開啟」都可進入，切換繁中、簡中、英文。[安裝步驟](INSTALL.md)
- [ ] 首次 GUI 只提供檢查和授權說明。確認版本、來源、摘要、指令、建立位置、權限及撤銷說明。確認套件尚無 root 管理能力。
- [ ] 由測試管理員暫開 SSH，只登入一次。在這次連線核對下列基準，執行已獨立驗證的 `authorize.sh` 全文。系統應要求正常管理員授權。核對低權限套件帳戶無法改寫 root 控制的檔案和父目錄，服務只有本機 socket。
- [ ] GUI 自動切換到隧道管理。按「檢查核心」驗證原生模組。登出 SSH，從 DSM 控制台關閉 SSH 並確認。接下來的連線、重新啟動、自啟選擇與移除皆由 DSM GUI 和獨立 Peer 驗證。
- [ ] 在 GUI 建立 `wg0`，NAS 本機產生私鑰。只複製公鑰及伺服器 Peer 片段，讓測試伺服器管理員登記。加入測試 Endpoint、指定的 AllowedIPs、`PersistentKeepalive = 25`、MTU 及服務目標。
- [ ] 按「立即連線」核對預覽，應只有分流路由、Endpoint 轉送限制及指定隧道位址。確認第一次驗證前「開機自動啟動」不可勾選。
- [ ] GUI 顯示實際類型 `wireguard`、近期握手及各 Peer 的 RX、TX。按「測試服務」並於 120 秒內確認。從獨立用戶端驗證 NAS 服務和雙向資料傳輸，核對 RX、TX 增量。確認後手動勾選自啟。
- [ ] 登出 DSM。使用測試 NAS 的既有排程重新啟動，或透過測試人員操作的標準電源管理程序完成第一次正常重新啟動。從開機開始到獨立 Peer 測試完成，不登入 DSM 或 SSH。
- [ ] 第一次開機後，在中繼端核對 NAS Peer 握手時間晚於開機時間，從獨立用戶端讀取 NAS 測試服務。保存時間與 RX、TX 增量。
- [ ] 重複上述無人登入開機與驗證。第二次仍須有新的握手、雙向流量和 NAS 服務回應。使用者登入前完成所有獨立端紀錄。
- [ ] 登入 GUI，取消自啟。確認已建立的連線仍在。登出，再重新啟動測試 NAS，等待網路和套件穩定，確認中繼沒有新握手且用戶端無法經隧道取得 NAS 服務。再登入 GUI，應顯示介面已停止、金鑰與設定保留。
- [ ] 核對 LAN 1、DNS、預設閘道、QuickConnect、其他套件及原有服務，記錄實際結果。保留當次試驗的套件中心和 GUI 畫面。

第一次終端機的唯讀核對可使用下列指令。若帳戶權限不足，由管理員在同一次連線中核對即可。

```sh
uname -m
uname -r
grep '^unique=' /etc.defaults/synoinfo.conf
grep -E '^(productversion|buildnumber|smallfixnumber)=' /etc.defaults/VERSION
ip route show default
ip -6 route show default
cat /proc/sys/net/ipv4/ip_forward
grep '^nameserver' /etc/resolv.conf
systemctl is-active pkgctl-SynoWG.service
```

授權之後、關閉 SSH 之前再檢查以下資料。應能看見 root 管理的版本目錄和本機 socket、正常的 DSM 套件服務及 helper 的 systemd 單元。[權限邊界](SECURITY.md)

```sh
sudo synowg preflight
sudo synowg status
sudo systemctl is-enabled synowg-helper.service
sudo systemctl status synowg-helper.service
sudo ls -ld /usr/local/bin/synowg /usr/local/libexec/synowg /usr/local/libexec/synowg/current \
  /usr/local/libexec/synowg/current/* /usr/local/etc/synowg /run/synowg /run/synowg/local.sock \
  /etc/systemd/system/synowg-helper.service /etc/systemd/system/multi-user.target.wants/synowg-helper.service
```

在獨立中繼端，僅讀取指定公開欄位。以實際測試介面名稱取代 `wgserver`。在獨立用戶端測試時，可使用受信任 CA 簽發、與測試服務名稱相符的憑證及測試專用靜態檔。以下範例將 `nas.test` 固定解析到隧道位址。

```sh
date -u
wg show wgserver latest-handshakes
wg show wgserver transfer
```

```sh
ping -c 3 10.77.0.2
curl --fail --max-time 10 --noproxy '*' --cacert lab-ca.pem \
  --resolve nas.test:5001:10.77.0.2 https://nas.test:5001/
```

| 階段 | 開機時間 | NAS Peer 最新握手 | RX / TX 增量 | 獨立端服務與延遲 | SSH 關閉、DSM 未登入 |
| --- | --- | --- | --- | --- | --- |
| 第一次手動連線 | — | 待填 | 待填 | 待填 | 由 GUI 操作 |
| 自啟第一次 | 待填 | 待填 | 待填 | 待填 | 待填 |
| 自啟第二次 | 待填 | 待填 | 待填 | 待填 | 待填 |
| 取消自啟後開機 | 待填 | 應無新握手 | 應無新資料 | 隧道應不可達 | 待填 |
| 卸載後開機 | 待填 | 應無新握手 | 應無新資料 | 隧道應不可達 | 待填 |

## 身分與設定

- [ ] 普通帳戶看不到主選單入口。以訪客、普通帳戶、會話過期、應用程式權限被撤銷的管理員分別開啟應用程式，均應拒絕。另從 DSM 正常設定應用程式來源 IP 限制，驗證拒絕與許可結果。
- [ ] 登出後，原有頁面在下一次重新驗證時清空狀態及對話框。跨來源和沒有專用標頭的變更請求應被拒絕。核對瀏覽器的回應、事件日誌及系統日誌均沒有秘密內容。
- [ ] 匯入有效的多 Peer、IPv4 與 IPv6 設定，確認兩個介面可以並存。分別編輯 Peer、保留或清除 PSK、測試 MTU、斷線和重連。以兩個管理員視窗先後編輯同一份設定，過期版本的儲存應被拒絕。
- [ ] 將 `PreUp = false`、`PostUp = false`、`PreDown = false`、`PostDown = false`、未知欄位、超長輸入、重疊網段和預設路由分別加入測試設定，確認被拒絕。一般匯出只含去密設定。
- [ ] 備份、還原、刪除隧道、升級和撤銷時，驗證同一次登入無法重複確認。以同一管理員重新登入並在五分鐘內重做相同操作，驗證加密備份和復原。確認私鑰不在前端回應中，必要時以另一輪系統維護試驗核對 `0700` 目錄和 `0600` 檔案。

## 故障與升級

以下各項使用獨立測試輪次，可先保存測試 NAS 快照或完整復原資料。影響核心、版本或權限模型的負向試驗可使用隔離客體或有對應官方韌體的另一台測試 NAS。保留 DSM 既有安全設定。

- [ ] 重複授權同一個可信版本。只有單一服務、單一 CLI 和單一開機連結。缺少依賴、來源或版本不符時回報非零並清理本次安裝。
- [ ] 開機初期延遲實驗網路及 DNS，確認 DSM 正常開機、介面按退避時間恢復。再做一次，於等待時停用自啟或停用套件，恢復網路後應無重試。
- [ ] 在中繼測試端暫時停止回應，再恢復連線。閒置或短暫斷線不應反覆重建網卡。測試從未握手、超過 180 秒的舊握手、近期握手但服務未開啟三種情況。
- [ ] 預先建立同名介面或重疊路由，確認不接管。操作中斷、設定套用失敗、手動取消和超過 120 秒未確認後應清理當次規則並恢復先前可用連線或原先停止狀態。
- [ ] 在 `ip_forward` 原值各為 0 與 1 的兩種實驗室基準測試 Endpoint，核對原值、LAN 1 和 DNS。再明確選用 Gateway，驗證指定來源至指定 LAN 的可達性、拒絕未授權來源、選用 NAT 與回程，停止後比對路由、防火牆與每介面的原值。
- [ ] 讓兩條 Gateway 使用同一個原先禁止轉送的 LAN。從 LAN 嘗試經 NAS 連到隔離環境第三個網段，預期仍被阻擋。停掉第一條時第二條的授權傳輸須正常，最後一條停用後才恢復原 LAN 旗標。原先已允許轉送的 LAN 另測既有轉送政策仍生效。
- [ ] 停用套件並重新開機。套件停用期間無介面、重試或轉送規則。再次手動啟動套件後依已確認的自啟選項恢復。
- [ ] 依正式套件升級順序更新測試 SPK，核對特權程式版本。以同一信任根的較新相容 `.swu` 驗證更新和回滾。另送未驗證、內容異動、同版及較舊測試更新，確認均被拒。首版只有同版附件時，升版驗收使用隔離實驗室的兩份測試發行。
- [ ] 在相容的官方 DSM 更新後以無人登入方式重新驗證。另於不相容核心或平台的測試環境確認只停止受影響的 WG 功能，留下設定、錯誤原因和修復指引，DSM 原有網路可用。

## 撤銷與卸載

- [ ] 從 GUI 關閉自啟、斷線並選擇 `REVOKE`。重新登入確認，核對畫面已偵測移除。重新安裝授權時，保留先前加密設定且自啟須重新選擇。
- [ ] 使用可永久刪除的測試金鑰，以 `PURGE` 和再次登入完成清除。套件中心解除安裝，重新開機。確認沒有服務、自啟連結、socket、CLI、受管版本目錄、管理選單及本案建立的路由或防火牆。核對完全清除時的資料目錄及保留時的預期差異。
- [ ] 讓另一個測試服務持有 WireGuard 介面後再跑一次撤銷。共用中的模組和其他服務的介面仍須可用。殘留查核命令可在獨立的維護驗收輪次執行。[移除與核對](RECOVERY.md)
