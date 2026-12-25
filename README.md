# SynoWG 1.0.0-0003 · DSM 管理頁診斷測試版

適用於 DS723+、r1000、DSM 7.4.1-90080 Update 2 的隔離測試機。0002 的登入管理員首頁可能顯示 DSM 通用錯誤頁，實機原因仍待確認。請先保留生產機現狀。[一行診斷及代碼表](https://github.com/sudogeeker/synology-wireguard-r1000/blob/main/docs/INSTALL.md#0003-管理頁診斷)

請使用已核對的單檔安裝器搭配 `--diagnose`。先檢查既有 0001 或 0002 檔案，再由 DSM 更新到 0003。更新會短暫停用套件，受管隧道可能中斷。既有 helper 與加密設定沿用原授權。重跑會跳過安裝。看到 `web-check ready` 後，在 90 秒內從已登入的管理員桌面開啟 SynoWG。只需回報 `SynoWG stage=` 開頭的行。

單檔安裝器 SHA-256 為 `a159cd4dfab73a1c99ba211d3272d0944d3a216ac502e2a07243cf6bd614f6c1`。使用完整的發行提交及獨立管道取得的 SHA-256 或 Ed25519 公鑰指紋驗證來源。

本分支的 `SHA256SUMS` 涵蓋此處的安裝器、SPK、管理工具、公鑰、授權指令及原始碼。要另外驗證發行簽章，先核對獨立取得的 `release.pub` 指紋，再用 OpenSSL 3 執行以下命令。

```sh
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig
sha256sum -c SHA256SUMS
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in SynoWG-install.sh -sigfile SynoWG-install.sh.sig
```

對應原始碼封存包含專案授權與修改、核對過的 WireGuard 相容核心模組與工具原始碼、建置及安裝腳本。WireGuard 與龍形圖示為 Jason A. Donenfeld 的註冊商標。[原始碼](https://github.com/sudogeeker/synology-wireguard-r1000/tree/e454710043fb32653cbf538dc2fcdca6d3597acf) · [授權與版權](https://github.com/sudogeeker/synology-wireguard-r1000/blob/e454710043fb32653cbf538dc2fcdca6d3597acf/package/NOTICE)
