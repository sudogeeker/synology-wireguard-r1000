# SynoWG · synology-wireguard-r1000

SynoWG 讓 Synology DS723+ 直接使用 Linux 核心的 WireGuard，從 DSM 桌面或 `synowg` 管理多條隧道。預設採 Endpoint 模式，由 NAS 主動連線至既有公網伺服器。執行時使用 `wireguard.ko`、原生 `wg` 和標準 WireGuard 資料格式，另附僅使用核心介面的 `wg-quick`。

目標為 AMD Ryzen R1600、x86_64、`r1000` 與 DSM 7.4.1-90080 Update 2。套件會核對 DS723+、DSM、核心、模組、依賴、實際介面類型及核心 WireGuard 查詢結果。`r1000nk` 不在支援範圍內。

**目前為實驗室驗收版本。DS723+ 實機、DSM 套件中心、登入授權與 QuickConnect 仍待實機驗證。** 實驗室已在隔離 Linux 命名空間與依 Synology 7.4-90080 GPL 原始碼重建的 x86_64 核心測試。

## 使用方式

1. 從本專案的 Release 取得 SPK、`authorize.sh`、`SHA256SUMS` 和簽章，先用獨立信任的專案公鑰核對檔案。
2. 在 DSM 套件中心手動安裝並啟動 SynoWG，從主選單以管理員開啟應用程式。初始畫面會列出發行版本、授權範圍與一次性指令。
3. 管理員在 NAS 終端機執行已驗證的初始化指令。它會先在 root 私有目錄重新核對 `synowg`，再安裝本機管理工具和 systemd 服務。回到 GUI 確認核心檢查結果後即可關閉 SSH。
4. 建立隧道，在 NAS 產生金鑰，複製公鑰與伺服器 Peer 片段。填入公網伺服器公鑰、Endpoint、必要的 AllowedIPs、MTU 和測試位址。也能匯入 `.conf`。命令鉤子、未知欄位及全域路由會被拒絕。
5. 預覽路由後立即連線。新設定有 120 秒確認期限，必須通過近期握手與指定服務測試才能確認。要在開機恢復該隧道，另行勾選自啟。
6. 解除安裝時先關閉自啟並斷線，再到管理工具撤銷授權，最後由套件中心移除 SPK。預設保留加密設定，永久清除需要明確選擇。

DSM 套件使用套件帳戶。管理員另行授權的 root 服務只接受本機 Unix socket 操作。普通套件升級不會替換這個服務。含秘密的備份留在 NAS 的加密儲存區。一般匯出會移除私鑰與 PSK。

## 管理命令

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

`status` 分別顯示模組、介面、最近握手、Peer 流量及服務測試。`test` 可使用隧道內的單一對端 IP 做 ICMP 探測，或指定 `IP:port` 測試 TCP。`disable` 取消自啟與重試，`down` 中止當前連線。`synowg --help` 列出其他操作。

## 建置與測試

建議使用可執行 `chroot` 的 Linux x86_64 開發環境，預留 12 GiB 給官方工具鏈與編譯產物。ARM64 開發機另需註冊 x86_64 的 QEMU binfmt。建置過程使用 Synology 官方 7.4 r1000 toolkit 90074、Go 1.26.12 和固定 SHA-256 的兩份 WireGuard 上游原始碼。

```sh
make verify-source
make build
make test
make test-linux
make package
(cd artifacts && sha256sum -c SHA256SUMS)
make clean
```

`make test-linux` 在新建的 mount、PID 和 network namespace 執行，需要原生 WireGuard 核心支援與管理權限。`make clean` 清除建置產物，`make distclean` 另清除工具鏈、下載快取與實驗室磁碟。GitHub Actions 會自動編譯、測試及上傳 SPK。

## 上游與授權

本專案保留 Andreas Runfalk 專案的提交歷史、MIT 授權及適用的 DSM 修補。WireGuard 模組、工具與 wg-quick 採 GPL-2.0，原始碼、修補與授權隨版本提供。WireGuard 是 Jason A. Donenfeld 的註冊商標。

- 原專案與開發參考。[runfalk](https://github.com/runfalk/synology-wireguard) · [vegardit](https://github.com/vegardit/synology-wireguard) · [Blackvoid](https://www.blackvoid.club/wireguard-spk-for-your-synology-nas/)
- 固定版本的上游。[wireguard-linux-compat 1.0.20220627](https://git.zx2c4.com/wireguard-linux-compat/tag/?h=v1.0.20220627) · [wireguard-tools 1.0.20260223](https://git.zx2c4.com/wireguard-tools/tag/?h=v1.0.20260223)
- 編譯工具與授權。[Synology 7.4 toolkit](https://archive.synology.com/download/ToolChain/toolkit/7.4) · [LICENSE](LICENSE) · [NOTICE](package/NOTICE)
