# SynoWG 1.0.0-0006 · DS723+ / r1000

[一行安裝](https://github.com/sudogeeker/synology-wireguard-r1000/blob/main/README.md#一鍵安裝) · [從 GUI 建立隧道](https://github.com/sudogeeker/synology-wireguard-r1000/blob/main/docs/INSTALL.md#從-gui-建立與驗證) · [測試報告](https://github.com/sudogeeker/synology-wireguard-r1000/blob/main/docs/TEST-REPORT.md)

按「立即連線」預覽路由並連線，首次握手後可選擇開機自啟。各介面可獨立設定「自動換埠」。CLI 使用 `sudo synowg watchdog wg0 5` 設定 5 分鐘，設為 0 關閉。服務測試改為選用。

一行安裝使用 `--upgrade-helper`，支援全新安裝及從 0001 至 0005 更新。升級時由原服務核對簽章並保留已授權設定，受管隧道可能短暫中斷。單檔安裝器 SHA-256 為 `0bfcbeab3bd703958e1a392f7db5e617018d5d3c4ee2a954cb07aeaeb770a560`。

本分支的 `SHA256SUMS` 涵蓋此處的安裝器、SPK、已簽章的 .swu、管理工具、公鑰、授權指令及原始碼。要另外驗證發行簽章，先核對獨立取得的 `release.pub` 指紋，再用 OpenSSL 3 執行以下命令。

```sh
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig
sha256sum -c SHA256SUMS
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in SynoWG-install.sh -sigfile SynoWG-install.sh.sig
```

對應原始碼封存包含專案授權與修改、核對過的 WireGuard 相容核心模組與工具原始碼、建置及安裝腳本。WireGuard 與龍形圖示為 Jason A. Donenfeld 的註冊商標。[原始碼](https://github.com/sudogeeker/synology-wireguard-r1000/tree/7b50ead75b35ad3e3245f6bc95f0c91d1b070156) · [授權與版權](https://github.com/sudogeeker/synology-wireguard-r1000/blob/7b50ead75b35ad3e3245f6bc95f0c91d1b070156/package/NOTICE)
