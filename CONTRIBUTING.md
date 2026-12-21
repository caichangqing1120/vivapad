# Contributing To VivaPad

VivaPad 是一个原生支持 **Windows、Linux、macOS** 的跨平台编辑器，采用**里程碑批次驱动（Milestone-Batch）**的敏捷开发流程。

## 开发与提交流程

1. **按里程碑批次推进**：围绕本地 `docs/specs/001-vivapad/plan.md` 中的单个里程碑（如 `M1`、`M2`、`M3`、`M4`）开展工作，每个功能必须保证 Windows、Linux、macOS 三端代码与构建完整可用，不在日常开发中将微小修复拆成数十个碎片 Issue。
2. **远端 PR 与三端 CI 验收**：
   - 每个里程碑创建 **1 个总括 Issue（Umbrella Issue）**，评论 `/claim` 获取机器人分配确认后，在该里程碑专属分支（如 `codex/m1-cross-platform-themes`）内连续完成全部子项。
   - 收口时提交 1 个汇总 PR（正文包含 `Closes #123`），由 GitHub Actions 原生三端矩阵（Windows / Linux / macOS）执行自动化测试与三端构建校验。
3. **Viva 框架边界**：保持 `go.mod` 中已固定的 Viva 版本稳定；除非阻塞核心跨平台功能且获用户明确同意，不在日常任务中频繁升级 Viva 依赖。

## 验证分级

### 日常子任务验证（秒级）

```sh
GOWORK=off go test ./internal/<pkg> ./cmd/vivapad -run '<FocusedTest>' -count=1
GOOS=windows GOARCH=amd64 GOWORK=off go vet ./internal/<pkg> ./cmd/vivapad
GOOS=linux GOARCH=amd64 GOWORK=off go vet ./internal/<pkg> ./cmd/vivapad
```

### 里程碑收口门禁（每个里程碑跑一次）

```sh
test -z "$(gofmt -l $(git ls-files '*.go'))"
GOWORK=off go vet ./...
GOWORK=off go test ./... -count=1
GOOS=linux GOARCH=amd64 GOWORK=off go build ./cmd/vivapad
GOOS=windows GOARCH=amd64 GOWORK=off go build ./cmd/vivapad
node tools/github/check-public-files.cjs
```

### 性能基线与群内发布工具

```sh
# 串行隔离 TMPDIR 运行性能基准（避免与宿主机其他 go test 进程争抢锁）
GOWORK=off go run ./tools/perfbench -quick -markdown
# 在同一台机器上交错测量两个检出，确保两边使用相同的 perfbench_test.go
GOWORK=off go run ./tools/perfbench -full -ab-base ../base -warmup 1 -rounds 11 -threshold 0.15 -markdown

# 生成 ≤10 行中文群公告（稳定版需在 release-notes/<version>.md 包含 >=3 天的 Beta soak 行）
node tools/github/release-notes.cjs --require-soak v1.2.0
node tools/github/group-notes.cjs v1.2.0

# 汇总无遥测 GitHub 下载量与外部 Issue 占比（可追加至本地 docs/metrics.md）
node tools/github/stats.cjs
```

三端打包命令参考：

```sh
# macOS (arm64)
GOWORK=off go tool viva package --target darwin --arch arm64 --format app --no-sign -o build/VivaPad.app
GOWORK=off go run ./tools/icon -app build/VivaPad.app

# Windows（需要 makensis）/ Linux
GOWORK=off go tool viva package --target windows --arch amd64 --format nsis,zip --no-sign -o build/packages
GOWORK=off go tool viva package --target linux --arch amd64 --format deb,tar.gz --no-sign -o build/packages
```

原生三端 CI 通过后，在对应任务的 `vivapad-packages-*` artifact 中提供未签名桌面包。

## 签名更新发布

- `.github/workflows/release.yml` 仅处理稳定版 `vX.Y.Z` tag。先构建、测试和打包，再与上一已发布稳定版的同平台压缩包生成增量补丁；补丁超过全量包的 60% 就不发布。应用内只信任该版本编入的公开 Feed 地址和 Ed25519 公钥。普通本地构建不联网检查，启动检查默认关闭。
- 首次发布前，在可信环境运行 `GOWORK=off go tool viva update-keygen`。把私钥设为仓库 secret `VIVA_UPDATE_KEY`，公钥设为仓库变量 `VIVAPAD_UPDATE_PUBLIC_KEY`。不要提交或打印私钥；换钥前要考虑已经安装的版本仍只信任旧钥。
- macOS 公开发布需要 `APPLE_SIGNING_IDENTITY`、`APPLE_API_KEY_ID`、`APPLE_API_ISSUER` 仓库变量，以及 `APPLE_CERTIFICATE`（base64 `.p12`）、`APPLE_CERTIFICATE_PASSWORD`、`APPLE_API_KEY_P8`（`.p8` 文本内容）secret。Windows 可配置 `WINDOWS_CERTIFICATE`（base64 `.pfx`）和 `WINDOWS_CERTIFICATE_PASSWORD`。没有这些 Windows 凭证时，Feed 仍要求 Ed25519 签名，但 Windows 可能显示 SmartScreen 提示。
- 本地可运行 `bash scripts/build-update-feed.sh RELEASE_DIR 1.2.3 HTTPS_BASE_URL [OS/ARCH=OLD_VERSION=ARCHIVE ...]` 验证签名、补丁生成和 `SHA256SUMS`，不会上传或发布。Linux `.deb` 由系统包管理器更新；可写目录里的归档安装可在应用内更新。

## 本地私有文件红线

严禁将 `docs/`、`specs/`、`plans/`、`screenshots/`、`captures/`、`plan*.md`、`spec*.md` 提交至 Git 或上传至 Issue/PR 附件。`tools/github/check-public-files.cjs` 会在提交前与 CI 中强制拦截。

## Update signing key custody and rotation

Keep the backup Ed25519 signing key offline and at least two offline copies of
each private key in separate locations. Never commit or print private keys;
only the active private key belongs in the channel's CI signing secret. Configure
`VIVAPAD_UPDATE_PUBLIC_KEY` and `VIVAPAD_BETA_UPDATE_PUBLIC_KEY` independently as
comma-separated public keys, primary first. A single public key still works.
Before rotating, ship both old and new public keys in a release signed by the old
key. Allow users to upgrade before switching the signing secret to the new key;
retain the old public key while older releases still need it.

## Viva dependency

`go.mod` requires `github.com/vivaui/viva v0.6.9` and replaces it with
`github.com/caichangqing1120/viva v0.6.1-0.20261127095051-9295ef07d6c4`.
This pins the tested fork while preserving upstream imports. Local VivaPad
commits `df3581a` and `42dd739` record clipboard/portability and GTK/Fcitx fixes;
`2035bc2` records synchronization through upstream `0ec90b26`.
TODO: verify fork commit `9295ef07d6c4`, upstream commit `0ec90b26`, and the
remaining fork-only patches in their owning repositories; those commit objects
are absent from this repository, so their ancestry and upstream status are unverified.

Batch fork synchronization at authorized milestone boundaries, review the
remaining patches, and pin the verified snapshot in `go.mod`/`go.sum`. Adopt an
official upstream tag and remove `replace` only after it contains all required
fixes; run native Windows, Linux and macOS tests and desktop package builds for
either change. TODO: identify the first upstream tag containing all required fixes.
