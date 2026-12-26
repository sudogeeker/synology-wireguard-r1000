# 從上游原始碼建置

## 版本與來源

這個 Git 倉庫沿用上游歷史，分支 `main` 的開發起點是 `5e91aa69362a1d45a6c76ffe1862e32f39c91bc0`。`upstream` 是 Runfalk 原專案，`origin` 是獨立的公開倉庫。Git remote 屬於各工作目錄的本機設定。從 GitHub 新複製時只會取得 `origin`。

| 輸入 | 固定值與核對 | 來源 |
| --- | --- | --- |
| DSM 7.4 Toolkit | `PkgVersion` 的 build 90074，GCC 12.2.0，r1000 平台環境與開發包 | [Synology](https://archive.synology.com/download/ToolChain/toolkit/7.4) |
| 7.4.1-90080 Update 2 | 清單的 DS723+ 檔名為 `synology_r1000_723+.pat`，DS725+ 為 `synology_r1000nk_ds725+.pat` | [Synology DSM 90080-2](https://archive.synology.com/download/Os/DSM/7.4.1-90080-2) |
| GPL 測試核心 | 7.4-90080 中 `r1000/linux-4.4.x.txz` 的 SHA-256 為 `b5f45017809b5f1cbf4258a561039a2bbf72b1b385026793d0417c68aa061290` | [Synology GPL Source](https://archive.synology.com/download/ToolChain/Synology%20NAS%20GPL%20Source/7.4-90080) |
| Kernel module | `v1.0.20220627`，commit `18fbcd68a35a892527345dc5679d0b2d860ee004` | [wireguard-linux-compat](https://git.zx2c4.com/wireguard-linux-compat/tag/?h=v1.0.20220627) |
| wg、wg-quick | `v1.0.20260223`，commit `49ce333da02056ae7b22ee2aeb6afe8aaed79b19` | [wireguard-tools](https://git.zx2c4.com/wireguard-tools/tag/?h=v1.0.20260223) |
| 管理工具與 CGI | Go 1.26.12，標準庫，`CGO_ENABLED=0`，Linux AMD64 v1 | [go.mod](../go.mod) · [版本參數](../build/versions.mk) |
| 測試依賴 | 測試客體使用已固定 SHA-256 的 Debian 套件。Playwright Core 1.66.1 另有 npm integrity | [基礎客體](../tests/qemu/debs.lock) · [systemd 客體](../tests/e2e/debs.lock) · [瀏覽器](../tests/browser/package-lock.json) |

建置前依來源清單核對三個 Synology 官方封存檔與兩份 WireGuard 原始碼的 SHA-256。`make verify-source` 另從 zx2c4 取得指定 tag，核對 commit、OpenPGP 簽署者指紋 `AB9942E6D4A4CFC3412620A749FC7012A5DE03AE`，將簽署版本的 `git archive` 與 WireGuard 官方 GitHub 鏡像原始碼逐檔比對。失敗時建置流程會停止。[來源摘要](../build/sources.lock) · [上游簽章核對](../scripts/verify-source.sh)

Toolkit 的 `include/generated/compile.h` 記錄編譯序號 90075。其核心版本為 `4.4.302+`，`CONFIG_SYNO_R1000=y`，SMP 與模組卸載開啟，`CONFIG_MODVERSIONS` 關閉。實驗室逐位元組比對 toolkit 的 `.config` 及公開 90080 原始碼的 `synoconfigs/r1000`，兩者 SHA-256 同為 `38f38a0397d23921cf7fbe06d66bfe56a7bdad12405b11113194acbd1981a3f4`。核心建置、載入及硬體驗收分別記於[測試報告](TEST-REPORT.md)。

## Linux 建置機

建議在可用 `chroot` 的獨立 x86_64 Linux 環境建置。一般編譯預留至少 12 GiB，完整實驗室預留 25 GiB 以上。主機需要 GNU make、Bash、tar、xz、gzip、coreutils、patch、curl、CA 憑證、Git、GnuPG、Python 3、OpenSSL 3、binutils、kmod、util-linux 和 Go。使用管理員授權的建置環境建立 chroot 及必要的 `/dev/null`、`/dev/zero`。在 ARM64 上需預先備妥 x86_64 的 QEMU user-mode、對應 binfmt 及交叉編譯器。

在 Debian 或 Ubuntu x86_64 上可用以下命令準備系統套件。請另備 Go 1.26.12，或使用支援下載指定版本的 Go 工具鏈。

```sh
sudo apt-get install -y build-essential git curl ca-certificates gnupg python3 openssl \
    binutils coreutils util-linux kmod patch xz-utils tar gzip shellcheck
git clone https://github.com/sudogeeker/synology-wireguard-r1000.git
cd synology-wireguard-r1000
make verify-source
make build
make test
make package
(cd artifacts && sha256sum -c SHA256SUMS)
```

`make build` 會自動抓取與驗證來源摘要。若建置帳戶沒有直接執行 `chroot` 的權限，可在獨立建置機採用 CI 的方式，以已授權的 `sudo make build/out/wireguard.ko` 完成原生部分，再以 `sudo chown -R "$(id -u):$(id -g)" build/out` 將輸出交回建置者。一般使用者執行後續的 `make build test package`。正式下載包與完整環境會留在 `build/cache` 和 `build/sdk` 供後續建置使用。

### 產物如何組成

- [原生編譯腳本](../scripts/native.sh) 在官方環境使用 `x86_64-pc-linux-gnu-` 及 DSM 的 Kbuild、headers、`Module.symvers`。Toolkit 的 libc 連結腳本在 `usr/lib64` 查找 `libc_nonshared.a`，建置環境會指向同一個官方 sysroot 裡的 `usr/lib/libc_nonshared.a`。
- [核心修補](../kernel/) 沿用 Runfalk 的 DSM netlink 裝置類型檢查，防止重複引入相容版本標頭，加入本機載入識別和每個核心介面的模組引用。所有 WireGuard 加密與協定實作均使用上游原始碼。
- [工具修補](../tools/kernel-only.patch) 將 `wg` 的 IPC 限於 Linux 核心。從 Linux `wg-quick` 套用補丁，保留手動啟停、端點 MTU 探測及分流路由。其[本機安全檢查](../internal/synowg/quick.go)與管理工具共用資料欄位驗證、介面建立、`wg setconf`、位址、轉送限制及依索引清理的程式碼。只接受核心介面。
- [DSM 應用授權查詢](../tools/synowg-app-priv.c) 以官方 7.4 SDK 的標頭及函式庫編譯，執行時使用系統的 `libsynosdk.so.7` 與 `libsynocore.so.7`。本專案只發行自行編譯的查詢程式。測試映像在本機暫時使用 SDK 的相依庫。
- [Go 工具](../tools/synowg/) 內嵌該次建置的原生資產。[低權限 CGI](../tools/dsmcgi/) 內嵌管理頁面及與 helper 位元組相符的初始化摘要。Go 採用 `-trimpath`、固定架構、停用 VCS 資訊和空 build ID。
- [SPK 打包](../scripts/package.py) 使用穩定順序、權限、擁有者及 `SOURCE_DATE_EPOCH=1771885467`。外層是 tar，`package.tgz` 使用 DSM 7.4 官方打包工具採用的 XZ。`INFO` 的 MD5 checksum 是套件格式欄位，發行驗證另使用 Ed25519 及 SHA-256。

`build/out/` 保存個別建置結果。`artifacts/` 包含 SPK、核對用的獨立檔案、授權指令、公鑰與 `SHA256SUMS`。`make clean` 清理輸出並保留工具鏈快取，`make distclean` 會另刪下載資料、SDK 與測試工作目錄。若以 root 建立過 SDK，完整清理也需相應權限。

## 隔離測試

打包後執行 `sudo bash tests/desktop.sh artifacts/SynoWG-r1000-DSM7.4-1.0.0-0006.spk`，使用官方 7.4 SDK 建置測試程式。測試在獨立的 chroot 內以 UID 102 呼叫 `JSConfigParser`，套件檔案由 UID 103 持有。先驗證嚴格 umask 下的封裝，再限制測試副本的 `ui` 目錄，確認解析器確實能重現入口消失。測試程式和 SDK 函式庫只供建置機使用。

單獨重現 DSM 通用錯誤頁時，先執行 `make lab-kernel`，再執行 `bash tests/qemu/suite.sh installer`。測試使用固定摘要的 0001、0002、0003、0004、0005 單檔安裝器及本次打包結果。無網卡客體內的 nginx 只監聽 loopback，透過低權限 SCGI 測試程式執行 SPK 的 CGI。測試用 nginx 的版本和摘要見 [nginx.lock](../tests/qemu/nginx.lock)。DSM 的 synoscgi、登入會話和套件管理由測試環境模擬。

一般 Linux 測試需主機核心已有 WireGuard 與 Netfilter 支援，可使用 mount、PID 及 network namespace。完整實驗室另需 QEMU system x86、處理 cpio 與 ext4 的工具、GCC 12、Node.js、npm 及 Chromium 相容瀏覽器。以下示範 x86_64 的套件名稱。ARM64 請另外安裝 `gcc-12-x86-64-linux-gnu`、`binutils-x86-64-linux-gnu` 和 `qemu-user`。

```sh
sudo apt-get install -y iproute2 iptables iputils-ping qemu-system-x86 gcc-12 \
    bc cpio bison flex libssl-dev libelf-dev e2fsprogs nodejs npm openssh-client fonts-noto-cjk
make test-linux
CHROMIUM=/usr/bin/chromium make test-qemu test-e2e
```

`CHROMIUM` 指向已安裝的瀏覽器執行檔。網路實驗的主機側使用新命名空間，客體只掛載自行建立的拋棄式磁碟。`test-e2e` 需要 `/dev/net/tun` 和 TAP。`tests/qemu`、`tests/e2e` 中的 PID 1、開關機、網卡與服務腳本只供隔離客體使用，請從 Makefile 進入各測試。完整實驗不需要 DSM 的 PAT、實體 NAS、外部 WireGuard 伺服器或路由器。

`make test-qemu` 會從 Synology GPL release 編譯 x86_64 測試核心和模組。以 toolkit 所附的 libhydrogen 和一次性測試金鑰產生實驗室使用的 initramfs 簽章，使用獨立測試憑證，保持原有 `synoconfigs/r1000`。這些金鑰、kernel、Debian 客體、SDK 和合成的身分資料都留在測試工作目錄。發行 SPK 不含測試資產。[核心建置](../tests/qemu/kernel.sh) · [跨核心驗收](../tests/e2e/run.sh)

## CI 與簽署

GitHub Actions 在 `main` 推送與 pull request 時驗證來源、編譯、測試、比對 SPK 和執行隔離 Linux 測試。從 Actions 頁選擇 **Run workflow** 並啟用 `lab` 可加入 GPL 核心、QEMU、Chromium、systemd、SSH 與跨核心互通。一般工作流程只有讀取原始碼的權限，會保留建置附件 14 天。發行私鑰位於簽署端。[工作流程](../.github/workflows/ci.yml)

```sh
gh workflow run ci.yml --ref main -f lab=true
```

正式發行以已提交且乾淨的 Git 工作目錄為準。管理工具內嵌的發行信任根是 [release.pub](../internal/synowg/release.pub)。專案維護者使用與公鑰配對的倉庫外私鑰，檔案權限應為 `0600` 或 `0400`。自行維護不同信任根時，先核對及提交自己的公鑰，再執行完整的編譯、驗收與初始化。

先執行 `make sign-update SIGNING_KEY=/secure/offline/synowg-release.pem`。檢查並提交產生的 `build/helper-update.txt` 及對應原始碼後再簽署整份發行。此文字檔只含公開的更新標頭與 Ed25519 簽章。`make package` 在編譯結果吻合時將簽章與標頭內嵌到單檔安裝器。安裝器將其與經驗證的程式副本組合，得到與 `.swu` 一致的位元組，交由原服務驗簽。本機修改導致摘要不符時仍可打包並在獨立客體全新安裝。從舊版授權升級的實驗需要匹配的公開簽章。

```sh
make release SIGNING_KEY=/secure/offline/synowg-release.pem
cd artifacts
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig
sha256sum -c SHA256SUMS
```

[簽署腳本](../scripts/release.py) 先核對簽署結果，再輸出 `.swu`、`COMMIT`、測試報告、對應原始碼封存及簽章清單。原始碼封存包含該提交的完整 Git 檔案和兩份已核對的 WireGuard 上游原始碼壓縮包。`.swu` 的簽章涵蓋平台、版本、核心模組及執行檔 SHA-256。只有較新且相容的版本可供更新。使用者驗收和來源核對方式詳見[安裝文件](INSTALL.md)。
