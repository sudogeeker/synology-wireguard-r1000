# <img src="package/icons/64.png" width="40" height="40" alt="WireGuard"> SynoWG · synology-wireguard-r1000

[![Build DSM 7.4 r1000](https://github.com/sudogeeker/synology-wireguard-r1000/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/sudogeeker/synology-wireguard-r1000/actions/workflows/ci.yml)

在 **Synology DS723+** 上用 Linux 核心執行 WireGuard，從 DSM 主選單或 `synowg` 管理多條隧道。預設由 NAS 主動連到既有公網 WireGuard 伺服器。NAS 沿用 DSM 的預設閘道及 DNS，只加入經核對的分流路由。選用的 IPv4 Gateway 可將指定來源轉送至直連 LAN，並選擇是否做 NAT。

**1.0.0-0001 為實驗室驗收版。** 已用隔離 Linux 網路及 Synology 90080 GPL 原始碼重建的核心驗證原生模組、握手、資料傳輸和重啟流程。DS723+、正式 DSM 套件中心、登入與應用權限、官方手機用戶端和 QuickConnect 尚待實機驗收。[測試報告](docs/TEST-REPORT.md) · [實機清單](docs/ACCEPTANCE.md)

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

上圖來自 Chromium 連到隔離客體中 SPK 的 CGI。畫面上的位址與公鑰均屬於一次性測試環境。

## 取得與安裝

### 一鍵安裝

**草稿階段請下載單一離線檔 `SynoWG-install.sh`。** 以有權限的帳戶登入 GitHub，從 v1.0.0-0001 的 Assets 下載，透過 File Station 上傳至測試 NAS。它內含簽署清單對應的 SPK，NAS 只需要本機工具，無須 GitHub 帳號或權杖。[草稿下載](https://github.com/sudogeeker/synology-wireguard-r1000/releases/tag/untagged-4e1a41a418c11d92d955)

管理員一次 SSH 登入，進入存放該檔案的目錄，比對獨立取得的完整檔案 SHA-256 後執行下列整段指令。指令會先將檔案複製到 root 私有目錄再核對。執行代表授權安裝並啟動套件、安裝 root 管理服務、載入模組及測試臨時介面。完成後關閉 SSH，在 DSM 主選單開啟 SynoWG 建立隧道、驗證握手與服務，再選擇是否自啟。[執行範圍與撤銷](docs/SECURITY.md) · [卸載](docs/RECOVERY.md)

```sh
sudo /bin/sh -eu -c '
  PATH=/usr/syno/bin:/usr/sbin:/usr/bin:/sbin:/bin
  umask 077
  d=$(mktemp -d /root/synowg.XXXXXXXX)
  trap "rm -rf $d" EXIT
  cp ./SynoWG-install.sh "$d/setup.sh"
  cd "$d"
  echo "de7bafab9d6d63883643409d469787afcfda9a2e0697d9794204108d33fa13a3  setup.sh" | sha256sum -c -
  /bin/sh ./setup.sh
'
```

也可以在可信任電腦使用已核對指紋的專案公鑰和 `SynoWG-install.sh.sig` 驗證單檔簽章。單檔版使用 `base64`、`sha256sum`、`flock`、`synopkg` 和 `systemctl`。正式 DSM 套件中心的接受情況待實機驗證。

```sh
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in SynoWG-install.sh -sigfile SynoWG-install.sh.sig
```

### 線上下載安裝

**需等 `v1.0.0-0001` 的簽署附件公開後才能線上安裝。** 管理員在 DS723+ 以 SSH 登入後，複製整段執行一次。NAS 需有 `curl`、`flock` 和支援 Ed25519 `-rawin` 的 OpenSSL。

```sh
sudo /bin/sh -eu -c '
  PATH=/usr/syno/bin:/usr/sbin:/usr/bin:/sbin:/bin
  umask 077
  d=$(mktemp -d /root/synowg-download.XXXXXXXX)
  trap "rm -rf $d" EXIT
  cd "$d"
  curl -fsSL --proto "=https" --proto-redir "=https" -o install-synowg.sh https://raw.githubusercontent.com/sudogeeker/synology-wireguard-r1000/main/install-synowg.sh
  echo "9b0c0a47a43a940a668b1da9ca264bfbecb3ae278b744e738575196a673b9957  install-synowg.sh" | sha256sum -c -
  /bin/sh ./install-synowg.sh
'
```

指令會核對[安裝腳本](install-synowg.sh)的 SHA-256。腳本使用內建公鑰驗證發行簽章及檔案摘要，安裝並啟動 SPK、授權本機 root 管理服務，再執行核心檢查。成功後可登出並關閉 SSH，從 DSM 主選單開啟 SynoWG，接續下方第 3 步設定隧道。

### 手動安裝與隧道設定

GitHub 倉庫公開供 CI 建置。草稿 Release 的簽署附件由有權限的帳戶下載。一般 Actions 產物可用來重現建置和核對位元組。第一次安裝請先用獨立取得的發行公鑰核對 Ed25519 簽章和 SHA-256。[發行頁](https://github.com/sudogeeker/synology-wireguard-r1000/releases) · [驗證與安裝](docs/INSTALL.md)

1. 在測試 NAS 的套件中心手動安裝並啟動 `SynoWG-r1000-DSM7.4-1.0.0-0001.spk`，從主選單開啟 SynoWG。
2. 比對初始化畫面的版本、來源、`synowg` 摘要與已驗證的 `authorize.sh`。由管理員暫開 SSH，在 NAS 終端機執行該指令一次。確認 GUI 偵測到管理服務和核心檢查成功後，登出並關閉 SSH。
3. 建立 `wg0`，讓 NAS 本機產生金鑰。複製公鑰或伺服器 Peer 片段交給伺服器管理員。編輯 Peer，填入伺服器公鑰、Endpoint、AllowedIPs、Keepalive、MTU 與服務目標。也可以匯入標準 `.conf` 的資料欄位。
4. 按「立即連線」核對路由。新設定須在 **120 秒內**完成指定服務測試並確認近期握手。確認後再依需要勾選「開機自動啟動」。用獨立的授權用戶端驗證經隧道存取 NAS。
5. 停用自啟會取消重試。「斷線」立即移除該條受管隧道。完整移除時先從「管理工具」撤銷授權，再由套件中心解除安裝。預設保留加密資料，永久清除須另行確認。

SPK 與 CGI 以低權限執行。管理員另行授權的 root 元件只接受本機 Unix socket 的固定操作，擁有獨立的執行檔、核心模組、配置和服務單元。相容升級需要驗證版本和專案簽章。一般匯出會省略私鑰與 PSK，含秘密的備份以加密方式保存在 NAS，備份與還原都要再次驗證管理員身分。[權限與網路](docs/SECURITY.md) · [升級、備份、回滾及卸載](docs/RECOVERY.md)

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
sudo synowg import wg0 /root/wg0.conf 10.77.0.1
sudo synowg preview wg0
sudo synowg up wg0
sudo synowg test wg0
sudo synowg confirm wg0
sudo synowg enable wg0
sudo synowg status
sudo synowg doctor
sudo synowg restart wg0
sudo synowg disable wg0
sudo synowg down wg0
```

`synowg --json status` 可讀取每個 Peer 的握手時間及 RX、TX。服務測試可指定單一隧道 IP 或 `IP:port`。`synowg --help` 列出 Peer、Gateway、備份、復原、去密匯出、日誌與撤銷命令。另附的 `wg-quick` 可由管理員手動測試獨立的暫時隧道。[手動工具用法](docs/INSTALL.md#管理員手動使用-wg-quick)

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
- `make test-qemu` 重建 Synology GPL 核心，以獨立客體測試發行模組、SPK 腳本、管理介面及失敗復原。
- `make test-e2e` 以真實 systemd、SSH、sudo、HTTPS、Chromium 及獨立 Linux Peer 驗證跨核心開機生命週期。DSM 帳戶、會話與套件控制環境由測試資料提供。
- `make clean` 移除建置輸出，保留下載與 SDK 快取。`make distclean` 另移除工具鏈、快取與實驗室磁碟。

GitHub Actions 在每次推送 `main` 或提出 pull request 時編譯並測試。選擇 **Run workflow** 並啟用 `lab` 可跑完整的隔離客體與跨核心驗收。[工作流程](.github/workflows/ci.yml) · [CI 紀錄](https://github.com/sudogeeker/synology-wireguard-r1000/actions)

## 上游與授權

本專案保留 Andreas Runfalk 原始提交歷史、MIT 授權及適用的 DSM 修補。WireGuard 核心模組、工具與 wg-quick 採 GPL-2.0。發行包提供對應原始碼、修補及授權。WireGuard 是 Jason A. Donenfeld 的註冊商標。

- 上游專案及開發參考。[runfalk](https://github.com/runfalk/synology-wireguard) · [vegardit](https://github.com/vegardit/synology-wireguard) · [BlackVoid](https://www.blackvoid.club/wireguard-spk-for-your-synology-nas/)
- 固定版本的上游。[wireguard-linux-compat 1.0.20220627](https://git.zx2c4.com/wireguard-linux-compat/tag/?h=v1.0.20220627) · [wireguard-tools 1.0.20260223](https://git.zx2c4.com/wireguard-tools/tag/?h=v1.0.20260223)
- 編譯工具與授權。[Synology 7.4 toolkit](https://archive.synology.com/download/ToolChain/toolkit/7.4) · [LICENSE](LICENSE) · [NOTICE](package/NOTICE)
