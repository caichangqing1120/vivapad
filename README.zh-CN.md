<div align="center">

<img src="assets/vivapad-icon.png" width="96" height="96" alt="VivaPad Logo" />

# VivaPad

**打开任何文本的最快方式。**  
从一行临时草稿到 10 GB 生产日志，macOS / Windows / Linux 三端原生，零等待、零丢失、零遥测。

[English](README.md) | 简体中文

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Platform-macOS%20%7C%20Windows%20%7C%20Linux-lightgrey)](#安装)
[![Zero Telemetry](https://img.shields.io/badge/Privacy-零遥测%20%2F%20纯本地-brightgreen)](#核心场景)

</div>

---

## 界面预览

<p align="center">
  <img src="assets/media/preview-light.png" width="92%" alt="VivaPad 主界面" />
</p>

<details>
<summary><b>命令面板 & 偏好设置</b></summary>
<p align="center">
  <img src="assets/media/preview-palette.png" width="48%" alt="VivaPad 命令面板" />
  <img src="assets/media/preview-settings.png" width="48%" alt="VivaPad 偏好设置" />
</p>
</details>

## 适合谁 / 不适合谁

| 适合用 VivaPad | 建议继续用 VS Code / Zed / IDE |
| :--- | :--- |
| 随手粘贴一段 JSON、SQL、JWT、报错日志，马上看、马上改 | 需要 LSP 跳转、断点调试、重型工程重构 |
| 秒开几百 MB 到 GB 级日志、CSV、NDJSON、`.gz`/`.zip`/`.tar.gz` | 需要内置终端与多人实时协作 |
| 把多个 Pod / 节点的日志按时间戳合并成一条时间线排障 | — |
| 处理 GB18030 / UTF-16 / 混合换行符等老旧编码文件 | — |

## 核心场景

### 1. 即时草稿本（零摩擦、零丢失）
- **随手记录永不丢**：未保存草稿自动生成标题并实时快照（≤ 1 秒）；可选的活草稿空间可在不弹窗打断的情况下归档，意外崩溃前自动紧急落盘，重启横幅一键恢复并可复制脱敏崩溃报告。
- **三层存储与多窗口安全状态**：设置、本机状态、运行时/会话数据分目录隔离，通过跨进程锁与合并写事务避免多个窗口互相覆盖。
- **便签** — 在「文件 → 便签」输入名称新建，或选择已有便签。每张便签独占一个标签页，停笔约半秒自动保存为本机纯文本。打开便签后，再从便签面板选择「将窗口收起到托盘」即可后台常驻，点击托盘或菜单栏图标返回。此功能需要桌面支持系统托盘或菜单栏。
- **全局热键可自定义**：可在偏好设置中选择草稿呼出热键，同时保留 macOS、Windows、Linux 的原生实现。
- **粘贴即处理 & 双栏速比**：粘贴 JSON、转义日志 JSON、XML、Base64、JWT 或 URL 编码内容时，底部智能条直接提示一键格式化/解码（单步可撤销）；空白页一键开启「双栏速比」草稿（支持最高 64 MiB 双侧可编辑对比、统一块复制与原子全采纳）。
- **三端全局热键、标签无损拆窗 & 剪贴板环**：支持 macOS（Carbon 免辅助权限）/ Windows / Linux（纯 Go X11）全局热键随时呼出草稿窗口；支持右键或拖出窗口松手「移至独立新窗口」（完整保留脏草稿、编码、BOM 与换行符）；`Primary + Shift + V` 纯内存剪贴板历史环，绝不落盘防泄密。
- **草稿回收站**：误关未保存草稿保留 7 天，随时预览恢复。

### 2. 巨型文本与日志工作台
- **原生沉浸标题栏 & 全尺寸一致体验**：三端自定义标题栏（macOS 原生标签与红绿灯融合、Windows/Linux 两层紧凑工作台顶栏，支持「紧凑标签 / 极简菜单」一键无闪烁切换）、外接滚轮平滑阻尼插值与编程连字开关；16–64 MiB 启用非阻塞后台异步语法高亮，> 64 MiB 支持视口软换行、跨屏选区复制与按行 PCRE 正则，状态栏透明展示大文件模式状态。
- **搜索所有打开的文档**  在查找栏选择「查找所有打开文档」，可同时搜索未保存的内容。结果默认按文件分组，每页最多 4,096 条。使用 F4 和 Shift+F4 跨页跳转。筛选、复制和导出仅作用于当前页。
- **全规模流式搜索 & 搜索结果 2.0**：`Find All in Open Documents` 流式覆盖 `> 64 MiB` 大文件标签，`Find in Files` 流式扫描最高 `2 GiB` 磁盘大文件（支持 `.gitignore`）；结果面板支持「按文件分组」折叠树、行内命中高亮、二次筛选与一键复制命中行/路径。
- **日志模式 2.0 & 归档包浏览器**：自动识别 logback / nginx / syslog / k8s JSON；大 `.log` 文件提供智能浮条，独立的**日志时间轴入口**支持密度与时间段截取；打开多文件 `.zip` / `.tar.gz` 诊断包自动展开归档浏览器并支持单遍交织合并时间线（`vp --merge a.log b.log.gz`，多行堆栈自动跟随）。
- **Log Filter 接力**：过滤结果可直接交给 Text Pipeline 或 NDJSON 视图，规则集支持 JSON 导入导出，形成过滤、变换、检查的一条工作流。
- **流式文本管道（`Primary + \`）**：纯 Go 零依赖实时执行 `grep | jq | cut | extract | replace | sort | uniq -c | unescape | pretty`，毫秒级预览并单步撤销写回，Log Filter 可直接接力到 Pipeline 或 NDJSON。
- **可滚动 JSON Diff**：大 JSON 文档支持独立滚动的语义差异视图，变化清晰且渲染有界。
- **流式虚拟结构化数据**：`O(viewport)` 流式虚拟 CSV / TSV 与 **NDJSON 表格视图**（直开 16–64 MiB 与 > 64 MiB 大表），支持拖拽调列宽（东亚 CJK 双宽等宽对齐）、**冻结首列**、右侧**行详情抽屉**（嵌套 `{JSON}` 自动美化与单字段复制）、HyperLogLog 流式列统计，以及支持超大文件的 **流式 JSON 树大纲**（`$['...']` 路径与子树一键复制）。
- **实时管道跟随**：`kubectl logs -f <pod> | vp -` 分块流式推送至只读标签并自动跟随末尾。

### 3. 顺手的迁移与生态
- **精简 7 菜单 & 智能命令面板**：顶部收拢为 `文件 / 编辑 / 选择 / 搜索 / 视图 / 工具 / 帮助`；命令面板空状态优先呈现最近与高频动作。
- **四套键位预设 + VS Code 主题导入**：一键切换 Notepad++ / VS Code / Sublime / JetBrains 键位；支持导入 VS Code `.json` 主题，内置多套护眼配色。
- **群内一键分享包**：主题、日志过滤规则集、代码片段可打包为单个 JSON 文件在群里直接互传。
- **纯 Go 语言包 & 外部扩展**：支持直接加载 Chroma `.xml` 语言包与 NDJSON 进程扩展（命令 / 菜单 / 行装饰 / 面板）。
- **无服务设置同步**：可将设置目录指向 iCloud / OneDrive / Git 文件夹，本机窗口状态与运行时数据仍保持隔离。
- **可选纯本地智能脱敏**：在偏好设置中启用后，本地识别并遮盖常见密钥与敏感值；默认关闭，不向任何服务发送内容。
- **公开扩展契约**：`EXTENSIONS.md` 说明受支持的进程扩展清单、权限、命令、菜单、行装饰与面板接口。

## 常用快捷键

> `Primary` 在 macOS 为 `⌘`，Windows / Linux 为 `Ctrl`。可在 **设置 → 快捷键管理** 切换预设或自定义。

| 功能 | 快捷键 |
| :--- | :--- |
| 命令面板 / 快速切换 | `Primary + Shift + P` / `Primary + P` |
| 流式文本管道 | `Primary + \` |
| 内存剪贴板历史环 | `Primary + Shift + V` |
| 查找 / 替换 / 目录中查找 | `Primary + F` / `Primary + H` / `Primary + Shift + F` |
| 逐个选中 / 全选 / 跳过同词 | `Primary + Shift + D` / `Primary + Shift + L` / `Primary + Shift + J` |
| 偏好设置 | `Primary + ,` |

## 安装

- **macOS / Linux 一行安装（支持 x64 & ARM64，自动校验 SHA-256 并链接 `vp`）**：
  ```sh
  curl -fsSL https://github.com/caichangqing1120/vivapad/releases/latest/download/install.sh | sh
  # 国内加速镜像（CNB 优先，异常自动回退 GitHub）：
  curl -fsSL https://cnb.cool/caichangqing1120/vivapad/-/releases/latest/download/install.sh | VIVAPAD_DOWNLOAD_SOURCE=cnb sh
  ```
- **macOS（Homebrew Cask）**：
  ```sh
  mkdir -p "$(brew --repository)/Library/Taps/caichangqing1120/homebrew-local/Casks" && \
    curl -fsSL https://github.com/caichangqing1120/vivapad/releases/latest/download/vivapad.rb \
      -o "$(brew --repository)/Library/Taps/caichangqing1120/homebrew-local/Casks/vivapad.rb" && \
    brew install --cask caichangqing1120/local/vivapad
  ```
- **Windows（支持 x64 & ARM64，PowerShell 一行安装 / Scoop）**：
  ```powershell
  irm https://github.com/caichangqing1120/vivapad/releases/latest/download/install.ps1 | iex
  # 国内加速镜像（CNB 优先，异常自动回退 GitHub）：
  $env:VIVAPAD_DOWNLOAD_SOURCE='cnb'; irm https://cnb.cool/caichangqing1120/vivapad/-/releases/latest/download/install.ps1 | iex
  # 或 Scoop：
  scoop install https://github.com/caichangqing1120/vivapad/releases/latest/download/vivapad.json
  ```
- **Linux（`.deb`，`amd64` / `arm64`）**：
  ```sh
  sudo apt install ./vivapad_*.deb
  ```

> **双源互备 & Beta 尝鲜通道**：一行安装脚本与应用内更新均默认使用 `GitHub` 并与 [CNB 国内镜像](https://cnb.cool/caichangqing1120/vivapad/-/releases) 双向自动回退（严格校验同一份 Ed25519 签名与 SHA-256）；在「偏好设置 → 关于与更新」可按需切换下载源（`GitHub` / `CNB`）及更新渠道（`Stable` / `Beta`）。

<details>
<summary><b>首次打开如遇系统拦截如何放行（当前版本未购买商业签名证书）</b></summary>

- **macOS**：推荐使用上方 `install.sh` 或 Homebrew 安装，脚本会自动清理隔离属性；若手动解压 `.zip` 拖入「应用程序」后被 Gatekeeper 拦截，在终端执行：
  ```sh
  xattr -dr com.apple.quarantine /Applications/VivaPad.app
  open /Applications/VivaPad.app
  ```
- **Windows**：若双击 `-setup.exe` 出现 SmartScreen 提示，点击 **更多信息** → **仍要运行**。

</details>

## `vp` 命令行

```sh
vp main.go:42:10                 # 跳转到第 42 行第 10 列
vp --wait main.go               # 等打开的标签关闭后再返回
vp .                            # 在运行中的实例打开当前目录
vp --new-file notes.txt         # 创建新文件
vp --diff old.json new.json     # 双栏语义对比
vp --merge pod-a.log pod-b.gz   # 多日志按时间戳合并成单条时间线
kubectl logs -f api-pod | vp -  # 实时流式跟随标准输入
vp --json payload.json          # 自动格式化并预览 JSON
vp --register-shell             # Windows：注册资源管理器右键菜单（--unregister-shell 移除）
```

## 反馈与构建

- **反馈问题**：点击菜单 **帮助 → 反馈问题…**，一键复制脱敏诊断信息（**绝不包含任何文件内容或路径**）直接发到群里或提交 GitHub Issue。
- **源码构建与验证**（Go 1.26+）：
  ```sh
  go run ./cmd/vivapad
  go test ./... -count=1
  go run ./tools/perfbench -quick -markdown
  ```

## 社区

[![LINUX DO Community](assets/badge-linuxdo.svg)](https://linux.do/)

认可并支持 [LINUX DO 社区](https://linux.do/)，感谢社区提供开源项目分享与交流的平台。

## 开源协议

[Apache License 2.0](LICENSE)
