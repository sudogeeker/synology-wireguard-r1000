# SynoWG 1.0.0-0002 · DS723+ / r1000

[複製一行安裝指令](https://github.com/sudogeeker/synology-wireguard-r1000/blob/main/README.md#一鍵安裝)

本版修正 DSM 7.4 主選單及管理頁入口。新安裝或從 0001 原地更新都可使用同一行指令。更新時沿用已授權的 helper 1.0.0-0001 和加密設定。安裝指令會在 NAS 上核對內建的 SHA-256 後執行。管理員授權包含以套件帳戶啟動應用程式、安裝 root 管理服務並測試原生核心介面。新版已通過 DSM Toolkit 解析器與隔離升級測試，正式 DS723+ 的桌面仍待實機驗證。

本分支的 `SHA256SUMS` 涵蓋此處的安裝器、SPK、管理工具、公鑰、授權指令及原始碼。要另外驗證發行簽章，先核對獨立取得的 `release.pub` 指紋，再用 OpenSSL 3 執行以下命令。

```sh
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig
sha256sum -c SHA256SUMS
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in SynoWG-install.sh -sigfile SynoWG-install.sh.sig
```

對應原始碼封存包含專案授權與修改、核對過的 WireGuard 相容核心模組與工具原始碼、建置及安裝腳本。WireGuard 與龍形圖示為 Jason A. Donenfeld 的註冊商標。[原始碼](https://github.com/sudogeeker/synology-wireguard-r1000/tree/8513d789316a1ba1e5c68956ef238ad8bb8a20ae) · [授權與版權](https://github.com/sudogeeker/synology-wireguard-r1000/blob/8513d789316a1ba1e5c68956ef238ad8bb8a20ae/package/NOTICE)
