# SynoWG 1.0.0-0005 · DS723+ / r1000

[一行安裝](https://github.com/sudogeeker/synology-wireguard-r1000/blob/main/README.md#一鍵安裝) · [從 GUI 建立隧道](https://github.com/sudogeeker/synology-wireguard-r1000/blob/main/docs/INSTALL.md#從-gui-建立與驗證) · [測試報告](https://github.com/sudogeeker/synology-wireguard-r1000/blob/main/docs/TEST-REPORT.md)

新版提供繁中、簡中和英文管理頁，集中顯示握手、收發、測試結果與開機自啟。Endpoint 與 ListenPort 均可留空。主動連線請填對端位址。若由對端發起握手，可查看介面啟動後的實際 UDP 埠。

一行安裝使用 `--upgrade-helper`，支援全新安裝及從 0001 至 0004 更新。升級時由原服務核對簽章並保留已授權設定，受管隧道可能短暫中斷。單檔安裝器 SHA-256 為 `189b2f05d68d05c27fa4666f16e6d47eeaeab8116cba85246702556addb8f5cc`。

本分支的 `SHA256SUMS` 涵蓋此處的安裝器、SPK、已簽章的 .swu、管理工具、公鑰、授權指令及原始碼。要另外驗證發行簽章，先核對獨立取得的 `release.pub` 指紋，再用 OpenSSL 3 執行以下命令。

```sh
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig
sha256sum -c SHA256SUMS
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in SynoWG-install.sh -sigfile SynoWG-install.sh.sig
```

對應原始碼封存包含專案授權與修改、核對過的 WireGuard 相容核心模組與工具原始碼、建置及安裝腳本。WireGuard 與龍形圖示為 Jason A. Donenfeld 的註冊商標。[原始碼](https://github.com/sudogeeker/synology-wireguard-r1000/tree/5820092b7ee0b359ab4b6659812a0bee2357c9ab) · [授權與版權](https://github.com/sudogeeker/synology-wireguard-r1000/blob/5820092b7ee0b359ab4b6659812a0bee2357c9ab/package/NOTICE)
