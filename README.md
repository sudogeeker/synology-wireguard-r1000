# SynoWG 1.0.0-0001 · DS723+ / r1000

[複製一行安裝指令](https://github.com/sudogeeker/synology-wireguard-r1000/blob/main/README.md#一鍵安裝)

本分支提供 DSM 7.4 實驗室驗收版的單檔安裝器、Ed25519 簽章以及對應原始碼。安裝指令會在 NAS 上核對內建的 SHA-256 後執行。管理員授權包含以套件帳戶啟動應用程式、安裝 root 管理服務並測試原生核心介面。正式 DS723+ 仍待實機驗證。

本分支的 `SHA256SUMS` 涵蓋此處的安裝器及原始碼。要另外驗證發行簽章，先核對獨立取得的 `release.pub` 指紋，再用 OpenSSL 3 執行以下命令。

```sh
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig
sha256sum -c SHA256SUMS
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in SynoWG-install.sh -sigfile SynoWG-install.sh.sig
```

對應原始碼封存包含專案授權與修改、核對過的 WireGuard 相容核心模組與工具原始碼、建置及安裝腳本。WireGuard 與龍形圖示為 Jason A. Donenfeld 的註冊商標。[原始碼](https://github.com/sudogeeker/synology-wireguard-r1000/tree/a51173b5e0f4db8d60a2b1f39ddd77e866871469) · [授權與版權](https://github.com/sudogeeker/synology-wireguard-r1000/blob/a51173b5e0f4db8d60a2b1f39ddd77e866871469/package/NOTICE)
