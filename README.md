# SynoWG 1.0.0-0004 · DS723+ / r1000

[一行安裝](https://github.com/sudogeeker/synology-wireguard-r1000/blob/main/README.md#一鍵安裝) · [管理頁修復及驗收](https://github.com/sudogeeker/synology-wireguard-r1000/blob/main/docs/INSTALL.md#0004-管理頁修復)

本版處理 DSM 登入管理員遇到的 `dsm_exit=7`。瀏覽器同源取得 `SynoToken`，CGI 與已授權服務獨立驗證 DSM 登入、管理員與應用程式權限。已驗證隔離環境中的登入流程、升級與核心隧道。DSM 7.4.1-90080 Update 2 實機結果仍待確認。

已有 0001 至 0003 的管理員可以一次執行 `--repair`，授權 SPK 與已簽署的 worker 更新，保留原監督程式、授權和加密設定。更新期間受管隧道可能短暫中斷。看到 `web-check ready` 後，從 DSM 主選單開啟 SynoWG。以 `home=200`、`status=200` 及管理頁的實際狀態為準。單檔安裝器 SHA-256 為 `70054e33a16ec3da262caf8e23ebf3d3441a2a1a1394b7dcf26566b1ea5627d4`。

本分支的 `SHA256SUMS` 涵蓋此處的安裝器、SPK、已簽章的 .swu、管理工具、公鑰、授權指令及原始碼。要另外驗證發行簽章，先核對獨立取得的 `release.pub` 指紋，再用 OpenSSL 3 執行以下命令。

```sh
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig
sha256sum -c SHA256SUMS
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in SynoWG-install.sh -sigfile SynoWG-install.sh.sig
```

對應原始碼封存包含專案授權與修改、核對過的 WireGuard 相容核心模組與工具原始碼、建置及安裝腳本。WireGuard 與龍形圖示為 Jason A. Donenfeld 的註冊商標。[原始碼](https://github.com/sudogeeker/synology-wireguard-r1000/tree/376ab326b46134810050d6c7368cd5a60a975ecd) · [授權與版權](https://github.com/sudogeeker/synology-wireguard-r1000/blob/376ab326b46134810050d6c7368cd5a60a975ecd/package/NOTICE)
