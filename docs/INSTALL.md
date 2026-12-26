# 安裝與第一次連線

本版適用於 DS723+、AMD Ryzen R1600、`r1000`、x86_64。目標韌體是 DSM 7.4.1-90080 Update 2。安裝與管理員授權可以一次完成。DS723+ 實機待驗項目列於[測試報告](TEST-REPORT.md)。

## 一鍵安裝

適用於全新安裝或更新已啟動的 0001 至 0005。透過 LAN 以 DSM 管理員登入測試 NAS 的 SSH 終端機，複製整行執行。更新期間受管隧道會短暫中斷。[發行檔、簽章與對應原始碼](https://github.com/sudogeeker/synology-wireguard-r1000/tree/3c2250d48965683c16af3fef9ab821f6dc6bacf3)

```sh
sudo /bin/sh -ec 'PATH=/usr/syno/bin:/usr/sbin:/usr/bin:/sbin:/bin; f=$(mktemp /root/synowg.XXXXXXXX); trap "rm -f $f" EXIT; curl -q -f --retry 2 --max-time 180 -o "$f" https://raw.githubusercontent.com/sudogeeker/synology-wireguard-r1000/3c2250d48965683c16af3fef9ab821f6dc6bacf3/SynoWG-install.sh; echo "0bfcbeab3bd703958e1a392f7db5e617018d5d3c4ee2a954cb07aeaeb770a560  $f" | sha256sum -c -; /bin/sh "$f" --upgrade-helper'
```

1. 指令使用 `curl` 經 HTTPS 下載固定版本的 `SynoWG-install.sh` 至 `/root` 下的私有暫存檔。SHA-256 固定在指令內。傳輸失敗或摘要不符時，指令回傳非零，移除暫存檔並在安裝前停止。
2. 安裝器核對機型、DSM 和核心版本，驗證內含 SPK，透過 DSM 的 `synopkg` 安裝或原地更新 0001 至 0005。它會在 root 私有目錄驗證 helper 副本，檢查桌面和 Web 入口，再依安裝狀態進行首次授權或已簽章的升級，最後執行 `preflight`。同一版本可重跑。套件目錄的副本變動時，摘要核對會拒絕啟用該副本。
3. 看到「安裝及核心檢查完成」即可關閉 SSH，重新整理已登入管理員的 DSM 桌面，從左上角 **主選單 → SynoWG** 接續設定公網伺服器。在 GUI 觀察首次握手並選擇是否開機自啟。[使用既有公網伺服器](#使用既有公網伺服器)

原地升級會先比對既有版本的三支程式摘要。`--upgrade-helper` 由管理員授權，原服務驗證更新簽章、版號、平台及核心模組後切換版本。保留既有授權、監督程式與加密設定。單獨安裝 SPK 僅更新套件部分。[升級與備份](RECOVERY.md)

## 桌面入口檢查

在已登入的 DSM 分頁保留協定、主機與連接埠，將路徑換成 `/webman/3rdparty/SynoWG/index.cgi`。使用主選單時搜尋 `SynoWG`，圖示為 WireGuard 官方紅龍。

- `SPK=1.0.0-0006 desktop=linked http_access=ok` 表示 DSM 的連結正確，低權限 `http` 帳戶能夠讀取選單和圖示並執行 CGI。`menu_cache=registered` 表示已在快取讀到這個應用程式，`pending` 表示還沒讀到，`unknown` 表示未取得快取。
- `loopback icon=200 cgi=403` 表示本機圖示請求成功、匿名管理頁請求遭拒。DSM 可以使用同一份 HTML 呈現多個錯誤碼。只有在 403 內容完整符合 CGI 固定拒絕文字時才顯示 `cgi_execution=confirmed`，通用頁面顯示 `anonymous=denied cgi_execution=unverified`。匿名探測的 `admin_home` 和 `admin_status` 一律為 `unverified`。
- `desktop=404`、`desktop=server-error` 或 `desktop=icon-error` 會讓一般安裝回傳失敗。診斷模式遇到 HTTP 404 或 5xx 仍會啟動本機觀察器，方便判斷 CGI 是否收到請求。

## 管理頁診斷

一般安裝完成即可開啟管理頁。需要檢查入口時，由管理員執行 `sudo /usr/local/bin/synowg web-check`。`--diagnose` 用於同版檢查，`--repair` 會在更新後追加一次診斷。

看到 `web-check ready` 後，**90 秒內從已登入的 DSM 主選單開啟 SynoWG 一次**。需要追加 DSM 驗證時，預期依序看到下列結果。

```text
SynoWG stage=cgi_enter result=1
SynoWG stage=challenge result=7
SynoWG stage=home result=200
SynoWG stage=status result=200
```

若 DSM 首次驗證即成功，會省略 `challenge`。核對管理畫面能讀取狀態後即可關閉 SSH。若失敗，只需回報 `SynoWG stage=` 開頭的行。頁面提示重新登入時，在同一個 DSM 網址以有權限的管理員登入並重新開啟。瀏覽器會自行完成驗證。

| 階段 | 數字與判讀 |
| --- | --- |
| `cgi_enter` | `1` 收到已核對程序來源的 CGI 入口事件。 `0` 本輪沒有觀察到，執行情況仍待確認。 |
| `observer_source` | `1` 本機來源身分無法確認，`2` 程序執行檔無法比對，`3` 事件格式錯誤。 |
| `cgi_io`、`cgi_path` | `cgi_io=1` CGI 請求解析或輸出失敗，`2` 寫入失敗。 `cgi_path=1` 無法解析 CGI 執行檔位置。 |
| `uid_root` | `0` 表示執行中的 CGI 有效 UID 為 0，已拒絕請求。 |
| `env_cookie`、`env_remote`、`env_server`、`env_port`、`env_agent`、`env_host` | `1` 缺少必要欄位，`2` 格式或長度不符。首頁 GET 允許省略 Host。 |
| `challenge` | `7` 表示首次導覽取得登入引導頁。須繼續等候已驗證的 `home` 與 `status`。若只有此行，請核對同一個 DSM 登入及瀏覽器顯示的驗證提示。 |
| `env_token` | `2` 表示驗證標頭格式或長度不符。 |
| `dsm_exec`、`acl_exec` | DSM 驗證或權限檢查程式啟動失敗，回報 errno。常見的 `2` 為檔案或載入器缺失，`13` 為權限不足，`110` 為逾時，`-1` 為未分類。 |
| `dsm_exit`、`acl_exit` | 子程序的非零結束碼。 `-1` 表示因訊號中止。 |
| `dsm_empty`、`dsm_output` | `0` 代表驗證程式成功結束但輸出空白，`1` 代表帳戶輸出格式無效。 |
| `account_lookup`、`not_admin` | `4` 帳戶無效、`5` 群組清單查詢失敗、`6` 管理員群組查詢或 GID 檢查失敗。 `not_admin=3` 為非管理員。 |
| `acl_query`、`acl_denied` | `2` 規則清單查詢失敗、`7` 清單配置失敗、`8` 有效權限查詢失敗。 `acl_denied=1` 為 DSM 明確拒絕。 |
| `origin`、`helper` | `origin=403` 同源或請求標頭未通過。 `helper` 的 `1` 表示本機通訊失敗，`2` 表示狀態回覆未就緒，`403` 表示本機管理服務拒絕。 |
| `home`、`status` | `home=200` 代表 CGI 已送出通過 DSM 驗證的首頁或其初始化資料。 `status=200` 代表隨後已送出管理服務確認安裝成功的狀態回應。仍須核對瀏覽器實際收到的回應及畫面。 |

觀察器限定本機、短時、單向。各請求獨立驗證，事件只包含階段編號和數值，不含工作階段識別資料。管理頁的驗收條件是管理員取得首頁並能讀取狀態，未登入及非管理員均遭拒絕。[逐身分驗收](ACCEPTANCE.md#管理頁診斷驗收) · [權限邊界](SECURITY.md#管理頁本機診斷)

## 離線安裝與獨立驗證

若 NAS 無法存取 GitHub，可在電腦下載同一份 `SynoWG-install.sh`。公開安裝分支另有簽章、公鑰、摘要清單與對應原始碼。指令固定的 SHA-256 為 `0bfcbeab3bd703958e1a392f7db5e617018d5d3c4ee2a954cb07aeaeb770a560`。[固定版本](https://github.com/sudogeeker/synology-wireguard-r1000/tree/3c2250d48965683c16af3fef9ab821f6dc6bacf3) · [下載安裝器](https://raw.githubusercontent.com/sudogeeker/synology-wireguard-r1000/3c2250d48965683c16af3fef9ab821f6dc6bacf3/SynoWG-install.sh)

若要獨立驗證安裝器，先從可信管道比對下節列出的公鑰指紋，在電腦以 OpenSSL 3 核對同一版本的 `SynoWG-install.sh.sig`。

```sh
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in SynoWG-install.sh -sigfile SynoWG-install.sh.sig
```

僅離線安裝需要用 File Station 上傳檔案，SSH 登入 NAS 後在檔案所在目錄執行下列指令。

```sh
sudo /bin/sh -eu -c '
  PATH=/usr/syno/bin:/usr/sbin:/usr/bin:/sbin:/bin
  umask 077
  d=$(mktemp -d /root/synowg.XXXXXXXX)
  trap "rm -rf $d" EXIT
  cp ./SynoWG-install.sh "$d/setup.sh"
  cd "$d"
  echo "0bfcbeab3bd703958e1a392f7db5e617018d5d3c4ee2a954cb07aeaeb770a560  setup.sh" | sha256sum -c -
  /bin/sh ./setup.sh --upgrade-helper
'
```

單檔安裝器有獨立的 `SynoWG-install.sh.sig`。安裝分支及 Release 草稿各自附上對應檔案的 `SHA256SUMS` 和簽章。以下為套件中心手動安裝程序。

## 手動安裝 SPK 與核對來源

從專案對應版本下載 SPK、`authorize.sh`、`synowg`、`SHA256SUMS`、`SHA256SUMS.sig` 及 `release.pub`。GitHub 的草稿 Release 只有具備相應權限的帳戶可見。Actions 的一般建置產物可供交叉比對。[GitHub Releases](https://github.com/sudogeeker/synology-wireguard-r1000/releases)

在可信任電腦使用 OpenSSL 3 和 GNU coreutils。先從獨立可信的交付紀錄取得公鑰指紋，再比對 `release.pub` 的完整 SHA-256。此處固定的是 PEM 檔案的雜湊，換行也計入。安裝畫面或可由套件帳戶改寫的資料夾無法單獨建立信任。

```sh
set -eu
echo 'd49833bc08f95b00cfd9d5e22890d03b993e8c26be5ce9aa43ce4c5be23f6eb0  release.pub' | sha256sum -c -
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig
grep -E '  (SynoWG-r1000-DSM7[.]4-1[.]0[.]0-0006[.]spk|authorize[.]sh|synowg|release[.]pub)$' SHA256SUMS > selected.sha256
test "$(wc -l < selected.sha256)" -eq 4
sha256sum -c selected.sha256
cat authorize.sh
```

取得全部發行附件時，可直接執行 `sha256sum -c SHA256SUMS`。專案的 Ed25519 簽章用於核對發行檔及 helper 的相容更新。DSM 套件中心仍依照 Synology 的第三方套件政策處理 SPK。

## 手動安裝的一次性授權

1. 先在測試 NAS 檢查「控制台 → 資訊中心」的機型與 DSM 完整版本。DS725+ 使用的 `r1000nk` 不相容。檢查 LAN 1 位址、預設閘道、DNS、QuickConnect 和其他套件連線，記錄基準。
2. 使用 DSM 管理員登入，開啟「套件中心 → 手動安裝」，選取已核對的 `SynoWG-r1000-DSM7.4-1.0.0-0006.spk`。依 DSM 畫面確認第三方來源，安裝並啟動。
3. 從主選單開啟 **SynoWG**。首次畫面會顯示管理工具版本、來源、摘要、指令、寫入位置及撤銷方式。比對畫面上的 `synowg` 摘要與已驗證的 `SHA256SUMS`，並逐行比對 `authorize.sh`。
4. 若從關閉 SSH 開始，由管理員在「控制台 → 終端機和 SNMP」暫時啟用 SSH。只在受信任的本地網路連線。用管理員帳戶進入 NAS 終端機，貼上**可信任電腦已驗證的 `authorize.sh` 全文**。`sudo` 直接在 NAS 終端機驗證。套件、瀏覽器與管理工具均不保存密碼。
5. 指令會在 `/root` 建立私有暫存目錄，複製後重新驗證 helper，通過才執行 `authorize`。helper 從自身內嵌資產安裝 `wg`、`wg-quick` 和 `wireguard.ko`，檢查平台、核心、依賴及臨時原生介面，建立受 root 控制的服務與管理命令。同一版本可重跑。若出現摘要錯誤，停止並從獨立來源重新取得發行檔。
6. 終端機回報授權成功後，回到 DSM。網頁每五秒更新，偵測到服務即進入管理畫面。按頂端的「模組就緒」或「檢查模組」重新執行核心檢查。登出終端機，回到 DSM 關閉 SSH。後續建立隧道、驗證、自啟、一般升級與撤銷均可在 GUI 完成。

套件中心的 Running 表示套件已啟動。請另行確認管理員能讀取首頁與狀態，再依序核對核心、介面、握手與服務。[初始化與撤銷的系統路徑及權限](SECURITY.md)

## 使用既有公網伺服器

範例中公網伺服器是 `10.77.0.1`、NAS 是 `10.77.0.2`、授權用戶端是 `10.77.0.3`。把 `vpn.example.com:51820` 換成自己的公網 Endpoint。請使用與 DSM、LAN、其他 VPN 及容器網路沒有重疊的隧道位址。

| 設定處 | 設定內容 |
| --- | --- |
| NAS | 產生自己的私鑰。伺服器 Peer 的 AllowedIPs 填 `10.77.0.1/32, 10.77.0.3/32`。 |
| 公網伺服器 | 保留既有伺服器與其他 Peer，只加入 NAS 的公鑰和 `10.77.0.2/32`。遠端用戶端各有獨立 Peer 與各自的 `/32`。 |
| 官方 WireGuard Client | 將伺服器設為 Peer，透過它將 `10.77.0.2/32` 送到 NAS。 |

公網伺服器需已容許這兩個指定 Peer 之間的轉送及回程。若它轉送原始封包，NAS 看到的是用戶端的來源 IP，因此必須把獲授權的用戶端 `/32` 加在 NAS 端**伺服器這個 Peer** 的 AllowedIPs。這個拓撲不要求 NAS 轉送 LAN。家庭路由器使用既有 NAT，NAS 主動向外送出 UDP，`PersistentKeepalive = 25` 可維持映射。

參照三份標準設定範本。角括號欄位必須在各自裝置替換。私鑰只留在所屬裝置。新增或修改既有伺服器需由該伺服器的管理員處理。[NAS](examples/nas.conf.example) · [公網伺服器](examples/server.conf.example) · [官方用戶端](examples/client.conf.example)

## 從 GUI 建立與驗證

1. 按「建立隧道」，輸入 `wg0`、`10.77.0.2/32` 和 MTU `1420`。第一次可留空 Peer 並儲存，NAS 會本機產生金鑰。
2. 在「公鑰」分頁複製「NAS 公鑰」或「伺服器 Peer 片段」，交給伺服器管理員註冊。
3. 按「新增對端」，填入伺服器公鑰、Endpoint、上述兩個 AllowedIPs、Keepalive `25`。如有 PSK，可寫入密碼欄位。編輯時留空沿用相同公鑰的 PSK，要移除 PSK 時，點選「對端」中的該列，再按「清除 PSK」。
4. 按「立即連線」，核對位址、路由與轉送範圍後連線。介面啟動後可直接離開管理頁。WireGuard 會等待對端完成握手。
5. 首次出現近期握手後，可以開啟「開機自啟」。已啟用的介面套用新設定後會保留自啟選擇。關閉自啟會停止故障重試，按「斷線」立即移除目前隧道。
6. 「測試服務」是獨立診斷。選擇 AllowedIPs 中的單一 `/32` 或 `/128` 主機，例如 `10.77.0.1` 執行 Ping，或 `10.77.0.1:443` 測試 TCP 連線。結果會顯示於總覽。要驗證另一方向，從授權用戶端連入 NAS 的隧道 IP 及實際服務埠。

## 握手逾時自動換埠

在介面總覽按「自動換埠」，選擇分鐘數並儲存，立即生效。預設為關閉。可選 3、5、10 分鐘或自訂 1 至 65535 的整數，填 0 關閉。此選項屬於個別介面的管理設定，與開機自啟分開記錄。

- 每五秒檢查運行中的受管介面。只要一個 Peer 距上次握手達設定時間，核心就會重新選擇本機 UDP 埠。從未握手的 Peer 以本次監控的第一次檢查為起點。沒有 Peer 時略過。
- 每次換埠後，該介面冷卻相同分鐘數。多個 Peer 同時逾時只換一次。狀態頁判斷握手過期的 180 秒與此設定各自計算。
- 新埠可在介面名稱下方查看。按「自動換埠」查看最近換埠時間，日誌事件為 `watchdog-port`。換埠沿用運行中的介面、Peer、路由及防火牆。下次啟動依儲存的 ListenPort 設定選埠。
- 適合 NAS 主動連向固定 Endpoint 的場景。依賴固定入站 UDP 埠的介面可保持關閉。若介面有長期離線的 Peer，啟用後該 Peer 也會觸發換埠。

```sh
sudo synowg watchdog wg0 5
sudo synowg status
sudo synowg watchdog wg0 0
```

## Endpoint 與 ListenPort 選填

| 欄位 | 留空時的行為 |
| --- | --- |
| `[Peer] Endpoint` | 等對端主動發來有效的 WireGuard 封包，核心再學習遠端位址及埠。對端必須能經現有網路到達 NAS 的 UDP 埠。 |
| `[Interface] ListenPort` | 核心於介面啟動時選擇 UDP 埠。查看介面名稱下方的 `UDP` 或 `synowg status`。重建介面後埠號可能改變。 |

兩欄可同時留空。匯入時可以省略整行，或寫成 `Endpoint =`、`ListenPort =`。編輯時清空已填值即可改回動態模式。儲存及匯出會略過這些空欄，核心選用的埠只供查看。

如需固定接收入站流量，填入對端已能到達的監聽埠。使用既有公網伺服器且 NAS 位於家庭 NAT 後方時，填公網 Endpoint 讓 NAS 主動連出，監聽埠可以留空。

## 匯入及編輯

「匯入 .conf」接受單一 UTF-8 設定，上限 64 KiB。預設從檔名取得介面名稱。匯入要含 PrivateKey，為已運行或已啟用自啟的介面儲存新設定後，按「套用變更」或「立即連線」，核對預覽並套用。伺服器公鑰與伺服器片段可複製，私鑰與 PSK 為只寫欄位。

| 區段 | 支援的資料 |
| --- | --- |
| Interface | PrivateKey、Address、ListenPort、MTU、Table（auto 或 off）、SaveConfig（false）、DNS（保存供匯出，DSM 仍使用現有 DNS） |
| Peer | PublicKey、PresharedKey、Endpoint、AllowedIPs、PersistentKeepalive |

限 32 個介面、每個介面 64 個 Peer、16 個位址及 256 個目的前綴。介面名稱以英文字母開始，長度上限 15，後續允許英數字、底線、連字號和小數點。服務保留 `lo`、`all`、`default` 等名稱。預設分流限 RFC 1918 IPv4 及 IPv6 ULA。禁止全域路由、重疊路由、重複公鑰、指向本機隧道位址的 AllowedIPs、未知欄位和命令鉤子。上傳資料先解析及驗證，套用時僅將裝置欄位送進 `wg setconf`。

預設勾選「為 AllowedIPs 建立分流路由」。匯入 `Table = off` 會取消這個選項，適用於管理員另行管理路由的 Endpoint。指定介面的探測可能成功，實際應用程式仍須有通往隧道的路由。預覽時確認路由清單，並在獨立用戶端驗證 NAS 服務。啟用 Gateway 時需要分流路由。

## 選用 Gateway 模式

只有明確需要外部用戶端訪問家中 LAN 時才開啟。例子假設 NAS 的直連介面為 `eth0`，家中網段是 `192.168.50.0/24`，允許用戶端 `10.77.0.3/32`，其餘流量維持 Endpoint 範圍。

1. 在隧道的「編輯 → 路由與 Gateway」開啟 IPv4 Gateway，填入實際 LAN 介面、指定來源與目的網段。來源必須落在某一個 Peer 的 AllowedIPs 內，目的必須是所選介面的直連私有網段或其子網。
2. 如需轉送，明確勾選按介面啟用。若 LAN 沒有返回隧道的路由，勾選 NAT。MASQUERADE 僅比對指定 LAN 出口、來源與目的。NAS 仍不寫入全機 `net.ipv4.ip_forward`。
3. 伺服器管理員在 NAS Peer 的 AllowedIPs 額外加入 `192.168.50.0/24`，並限制授權來源。遠端用戶端在伺服器 Peer 的 AllowedIPs 加入同一目的網段。NAS 自身的 AllowedIPs 繼續指向遠端。
4. 先預覽，再測試授權主機、拒絕範圍與回程。切換至 Endpoint 時取消 Gateway 並套用。

## CLI 對照

日常 GUI 操作不需要終端機。若在受控測試環境使用 CLI，執行 `sudo /usr/local/bin/synowg --help` 可列出引數。具名設定檔應由 root 持有，使用 `0600` 權限。可用 `-` 從標準輸入讀取設定。狀態支援 `--json`，錯誤會回傳非零。

```sh
sudo synowg preflight
sudo synowg import wg0 /root/wg0.conf
sudo synowg preview wg0
sudo synowg up wg0
sudo synowg status
sudo synowg enable wg0
sudo synowg doctor
sudo synowg --json status
sudo synowg logs
```

`synowg up` 與 `restart` 在 CLI 會先取得路由預覽。明確選擇 `enable` 才會保留自啟決定。`peer-set wg0 FILE` 讀取一個 Peer 區段，`peer-remove wg0 PUBLIC_KEY` 移除指定 Peer，`test wg0 IP[:PORT]` 可執行單次服務測試。需要固定測試位址時用 `target wg0 IP[:PORT]` 儲存，再執行 `test wg0`。需要 Gateway 時可用 `sudo synowg gateway wg0 eth0 10.77.0.3/32 192.168.50.0/24 --forward --nat`。`sudo synowg endpoint wg0` 選擇 Endpoint 模式，執行 `sudo synowg up wg0` 套用。

## 管理員手動使用 wg-quick

一般使用請從 GUI 或 `synowg` 操作。管理員也能以另一個名稱，在完成授權的測試機手動建立暫時性 Endpoint。使用 root 持有、權限 `0600` 或 `0400` 的一般檔案，檔名須為介面名稱加上 `.conf`。請使用已授權位置的工具。手動模式需要 Bash、flock、ip、iptables，IPv6 另需 ip6tables。

```sh
sudo synowg preflight
sudo /usr/local/libexec/synowg/current/wg-quick up /root/manual0.conf
sudo /usr/local/libexec/synowg/current/wg show manual0 latest-handshakes
sudo /usr/local/libexec/synowg/current/wg show manual0 transfer
sudo /usr/local/libexec/synowg/current/wg-quick down manual0
```

此版 `wg-quick` 支援 `up`、`down` 和去密的 `strip`。限制與匯入相同，包含禁止命令鉤子與全域路由。它用 `/run/synowg-quick/` 的 root 私有紀錄核對介面索引、隨機別名、核心類型及設定摘要。已啟動的手動介面使用原設定重跑會先查驗狀態。改版、換設定或撤銷授權前請先 `down`。設定檔遺失時仍可用介面名稱清理。

手動模式由執行者負責連線及斷線，不加入 GUI、自啟、換埠或備份。套件啟停管理的是 `synowg` 隧道。若仍有手動隧道，撤銷程序會提示先清理。管理員另存的 `.conf` 由本人保管及刪除。
