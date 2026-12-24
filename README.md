# CommBox —— 通信调试工具

一个跨平台的串口与网络调试工具:命令行 + macOS / Windows 原生桌面版,共享同一套核心引擎(`core/`)。支持串口、TCP/UDP 服务端与客户端、串口↔网络透传、HTTP 客户端、虚拟串口,以及全量 SQLite 收发存档。

> 📖 完整使用说明见 **[CommBox 使用手册](docs/CommBox使用手册.md)**。
>
> ⬇️ 下载：[Gitee 发行版](https://gitee.com/sun_xuanqi/serial-tool/releases)（国内推荐） · [GitHub Releases](https://github.com/xiaolengWangWang/serial-tool/releases)，两边安装包相同。

## 目录
- [目录结构](#目录结构)
- [命令行](#命令行)
- [桌面版功能总览](#桌面版功能总览)
- [工作模式](#工作模式)
- [HTTP 客户端](#http-客户端)
- [虚拟串口](#虚拟串口macoslinux)
- [数据存储](#数据存储)
- [快捷键(macOS)](#快捷键macos)
- [构建](#构建)
- [安卓版](apps/android/README.md)
- [鸿蒙 5／NEXT 原生工程（尚未构建 HAP）](apps/harmony/README.md)

## 目录结构

```
resources/        资源：应用图标(.ico/.icns)、logo、macOS Info.plist
core/             核心代码：三端共用引擎(连接、收发、存储、分析、HTTP、更新、工具箱)
  aiattachment/   AI 附件解析(文本 / DOCX / PDF / 图片)
apps/
  android/        Android 手机/平板版(Kotlin):USB、蓝牙、TCP/UDP、Modbus、APK 更新
  harmony/        HarmonyOS Stage 源码初版：TCP/UDP 与中文收发，尚未构建 HAP
  macos/          macOS 桌面版(Cocoa + CGo)
  windows/        Windows 桌面版(walk)，直接集成独立 VirtualCOM Go 模块
  linux/          命令行版:Linux 发布;Windows 包里的 CommBox-CLI.exe 也由它构建
scripts/          Windows 打包脚本
docs/             使用手册、Windows GUI 设计速查、当前版本发布说明
```

## 命令行

```bash
go build -o commbox ./apps/linux

./commbox -list                                             # 列出串口
./commbox -version                                          # 显示版本号
./commbox -port /dev/tty.usbserial-0001 -baud 115200 -eol crlf   # 文本收发
./commbox -port /dev/tty.usbserial-0001 -baud 9600 -hex -hex-send # HEX 收发
./commbox vserial --host 127.0.0.1 --port 7000              # 虚拟串口(桥接 TCP 到本机串口设备)
```
Windows 串口名可写 `COM3`。`./commbox -h` 查看全部参数。

## 桌面版功能总览

- **收发**：每条数据带毫秒时间戳并区分发送 / 接收；HEX 发送默认开启，HEX / 文本显示可切换；定时发送（最小间隔 10 ms）与循环发送；**历史连接**下拉从数据库读最近 5 个配置，选中自动回填。
- **连接状态**：显示模式、地址、串口参数、运行时间，收发 / 重连 / 错误为本次应用运行累计；被远端断开时按钮与状态自动同步。TCP 客户端首次连接与虚拟串口拨号 10 秒超时。
- **断开日志**写明是哪一端断的：本端主动断开、服务端断开、客户端断开还是链路中断，附断开方式（收到 FIN / 连接被重置 / 读取超时）、对端地址、本次连接时长、本次连接的收发字节与帧数和底层错误；同一条记录写入 SQLite。
- **实时监控**独立窗口：批量刷新并限长、关键字过滤、HEX / ASCII 切换；连接日志每行带时间戳并按错误 / 连接分级高亮，可清空、复制、导出。
- **HTTP 工作区**（macOS ⌘⇧U）：方法 / URL、总超时与连接超时、跟随重定向、跳过 TLS 证书校验，请求头与请求体编辑，「运行 cURL」直接执行、cURL 导入与生成（支持 Chrome「复制为 cURL」的 `$'...'` 写法），响应正文 / 响应头分页与 JSON 格式化，响应正文上限 64 MiB。
- **工具箱**：CRC16 Modbus / CCITT-FALSE、CRC32、XOR、SUM、Base64、HEX↔文本、HEX↔十进制（大 / 小端、有符号）、十进制→HEX、Unix 时间戳（自动识别毫秒），结果可复制。
- **现场排查提示**（Windows）：串口下拉附设备名（如 `COM5  USB-SERIAL CH340`），方便认出转换线；手动发送后 1 秒内没收到数据，发送区下方按模式提示排查方向；Modbus 异常应答在数据表标红并附异常码含义；串口被占用或找不到时，提示里写明是哪个端口。
- **本地分析**：Modbus RTU / TCP（区分请求与应答，读寄存器应答列出寄存器值，异常应答附异常码含义；串口服务器透传时 TCP 上的 RTU 帧按 CRC 识别）、IPv4 头、数值候选（Modbus 帧取寄存器数据；UInt16 大小端，UInt32 / Float32 按 ABCD / BADC / CDAB / DCBA）。**数据库分析**可多选数据目录内的 SQLite 文件（⌘ / Shift 多选或全选），按时间、RX / TX 只读查询，最新条数最高 1,000,000（所选文件合计），8 MiB 负载上限、20 条详细解析，省略范围明确显示，不上传 AI。
- **AI 深度分析**（默认关闭，需配置服务与 Key）：
  - macOS：在分析中心内流式对话。点击即发送当前报文、选中报文或数据库报告，回答在结果区逐段显示；可停止并保留部分回答，在下方输入框继续提问，对话自动存入本地 Markdown。
  - Windows：右侧 AI 面板与历史数据分析窗口共用流式对话，可停止、追问、复制与导出；疑似 Modbus 帧附带本地功能码、字节数与 CRC 结论；长报告截取前 32 KiB；服务错误说明 Key、余额、限流或网络原因。AI Key 存 Windows 凭据管理器。
  - Windows 对话可添加文本日志、CSV、JSON、DOCX、可选中文字的 PDF 和 PNG / JPEG / GIF / WebP 图片；附件随提问发送，图片需使用支持视觉的模型（DeepSeek 可选 `deepseek-flash`）。支持多选或分批添加，列表显示附件数量并可逐项移除；重复路径自动跳过，单个文件失败不会取消其他有效附件。每次最多 6 个附件，文本提取上限 64 KiB / 个，PDF / DOCX 文件上限 5 MiB / 个，PDF 单页解压内容上限 4 MiB，图片上限 2 MiB / 个且不超过 3200 万像素；扫描版 PDF 暂不支持。PDF 在独立进程中解析，限时 20 秒；对话累计文字上限 512 KiB、图片编码上限 24 MiB。
- **在线更新**（帮助 → 检查更新）：启动时自动检查（可关闭），同时查询 Gitee 与 GitHub，一样新时优先从 Gitee 下载，出错自动换另一边；只在新版本带本平台安装包时提示，下载后校验 SHA256。Windows 软件内安装：替换程序目录里的文件后重启生效，按已安装的 GUI 包或完整包选择更新包，失败时恢复原文件；macOS 按芯片匹配 DMG，下载后打开。

## 工作模式

| 模式 | 说明 |
|---|---|
| **串口** | 串口收发,可配置波特率/数据位/校验/停止位 |
| **TCP** | 用**角色**开关切换服务端/客户端。服务端可选"监听网卡"(`0.0.0.0`=所有网卡/具体 IP/`127.0.0.1`=仅本机);客户端填服务器 IP |
| **UDP** | 同上,UDP 服务端回复最近一次来包的客户端 |
| **串口服务器** | 串口 ↔ 网络双向透明透传;可配置协议(TCP/UDP)、角色、地址 |
| **HTTP 客户端** | 见下 |
| **虚拟串口** | 见下(仅 macOS/Linux) |

**IP 与端口分开填写**;IP 为下拉框,自动列出本机所有网卡地址,也可手输。TCP 服务端发送广播到全部客户端。

## HTTP 客户端

像 curl 一样调 HTTP 接口,自动保持 Cookie 会话(可先登录再调受保护接口)。

**发送框格式**:第一行 `[方法] 路径`(方法省略默认 GET),其后为请求头行,空行后是 body。

```
POST /login
username=admin&password=secret

```
再发:
```
GET /api/v1/health
```

- 方法:GET / POST / PUT / DELETE / PATCH / HEAD / OPTIONS
- body 以 `{` 或 `[` 开头自动设 `Content-Type: application/json`,否则表单;自定义头可覆盖
- 不自动跟随重定向(直接显示 3xx + Set-Cookie,Cookie 仍存入会话)
- 响应显示耗时、字节数,JSON 自动缩进
- 连接期间复用同一 Cookie jar

**直接运行 cURL**:发送框粘贴以 `curl` 开头的命令(可多行 `\` 续行,支持 Chrome「复制为 cURL」)即按 cURL 参数执行,方法、请求头、`-d`/`--data-*`/`-F` 请求体、`-u`、`-b`、`-k`、`-L`、超时都生效;只解析参数,不经过 shell。macOS HTTP 工作区的「运行 cURL」同样直接执行;Windows 工作台「导入到请求」后勾选保留请求体再发送。

```
curl -X POST 'http://192.168.1.10:8080/api/login' \
  -H 'Content-Type: application/json' \
  --data-raw '{"user":"admin","pass":"secret"}'
```

## 虚拟串口(macOS/Linux)

把一个 TCP 端点桥接成本机虚拟串口设备,供任意串口软件打开(内置等价于 `socat PTY,raw TCP:host:port`)。

- 菜单 **操作 → 虚拟串口映射**(⌘⇧V)打开管理窗口
- 填 IP + 端口 → **添加映射**,生成设备如 `/tmp/CommBox-vserial-<PID>-1`(设备名带进程 PID,多实例不会撞名)
- **后台常驻,可同时多个**,与主连接互不影响
- **自动重连**:被桥接的服务端空闲断开后,设备保留并自动重连
- 在"串口"模式点刷新,列表会包含这些虚拟串口设备,可直接打开
- 用法:`screen /tmp/CommBox-vserial-<PID>-1 115200`,或用另一个串口工具/本工具第二实例打开

macOS/Linux 使用 PTY，无需额外驱动。Windows 不提供 TCP→虚拟串口创建入口，可使用下面的 VirtualCOM 免驱动端口。

### Windows：连接 VirtualCOM 免驱动端口

在 CommBox 的「工具 → 虚拟串口管理」中创建一对端口，例如 COM10 ⇄ COM11；两项留空可自动分配编号，无需启动其他程序。管理页支持查看状态、占用程序、双向传输量，以及启停和删除。在两个 CommBox 窗口中分别选择「串口 → 刷新串口」，打开两端即可双向收发。命令行的 `-list` 和 `-port COM10` 同样支持这些端口。

连接后界面显示「免驱动」和「串口参数不生效」。VirtualCOM 传输原始字节，不实现波特率、数据位、校验、停止位及控制信号，未适配的第三方串口软件仍无法直接使用它。关闭管理窗口后端口继续工作，退出创建端口的 CommBox 实例时释放；重新创建串口对后需重新连接。也可使用发布包附带的独立 `VirtualCOM-GUI.exe`。

核心代码和管理界面来自 [独立 VirtualCOM 仓库](https://github.com/xiaolengWangWang/virtualcom)，由 `go.mod` 固定版本；主仓库不再维护重复源码。

物理串口及驱动提供的 COM 口仍使用原串口库。使用步骤与实现说明见 [VirtualCOM 适配说明](docs/virtualcom-commbox-compat.md)。

## 数据存储（SQLite v1.6.0 / Schema v2）

CommBox v1.1.4 使用新的统一通信事件库。新库采用独立的 Schema v2，不兼容旧版 `events` 表结构；启动时不会自动修改、迁移或导入旧数据库。升级前请备份现场数据，旧数据库文件会保留在原位置。

| 数据表 | 用途 |
|---|---|
| `volume_meta` | Store UID、Volume ID、分卷序号、前序分卷及卷状态 |
| `sessions` | 通信会话、协议、连接目标及会话统计 |
| `events` | TX / RX / SYS 事件、时间、状态、连接信息和摘要 |
| `event_payloads` | 与事件一一关联的原始通信 BLOB |

Windows 数据目录为 `%AppData%\CommBox\data`，macOS 为 `~/Library/Application Support/CommBox/data`。数据库、WAL、SHM 总大小达到 **50 MiB** 后自动切卷，后台每 500 ms 检查；封存分卷压缩为 gzip，并生成 SHA-256 清单。分析窗口可按时间和方向跨卷连续查询。

Recorder 写入失败时会保留失败批次 Sidecar，最大 256 MiB，并记录 SHA-256。程序不会在启动时盲目重放；用户可在数据库管理窗口显式执行核对和幂等恢复。Windows 与 macOS GUI 提供数据库分析、诊断 ZIP 导出和失败批次恢复入口。

诊断 ZIP 只包含分卷链、SQLite 完整性检查、Recorder 状态及失败批次/归档摘要，不包含原始报文、数据库文件、设备目标地址、用户设置或凭据；错误信息中的本机数据目录路径会脱敏。为控制诊断导出的内存占用，Sidecar 摘要读取上限为 64 MiB；超过时只记录限额警告，显式恢复仍支持 256 MiB。Linux 版本提供命令行工具，不包含桌面数据库管理窗口。

## 快捷键(macOS)

| 快捷键 | 功能 |
|---|---|
| ⌘L | 连接 / 断开 |
| ⌘↩ | 发送一次 |
| ⌘T | 定时发送开关 |
| ⌘R | 刷新串口 |
| ⌘⇧V | 虚拟串口映射 |
| ⌘⇧D | 打开数据库目录 |
| ⌘K | 清空接收区 |
| ⌘E | 导出接收数据 |
| ⌘⇧H | HEX 显示开关 |
| ⌘⇧M | 监控窗口 |
| ⌘X/C/V/A | 剪切 / 复制 / 粘贴 / 全选 |
| ⌘Q | 退出 |

## 构建

本仓库支持 Windows、macOS、Linux 和 Android 构建。CommBox v1.1.5 桌面正式交付范围为五个平台目标：Windows x64、macOS Intel、macOS Apple Silicon、Linux AMD64、Linux ARM64；Linux 交付为命令行版。

GitHub Actions 的 `Build and release CommBox` 工作流可手动运行，`scope` 默认是 `windows`。选择 `desktop` 会构建上述五个平台；选择 `all` 会额外构建 Android；`windows-android` 则构建 Windows 与 Android。正式发布还要求 Windows/macOS GUI、真实串口 loopback 和存储压力验收确认。所有构建、Race Detector、安装包检查及 SHA256 校验通过后，才允许创建正式 Release。macOS / Linux 本机打包入口为 `bash scripts/build-unix.sh`。

GitHub 发布成功后运行 `Sync GitHub release to Gitee` 工作流，输入已发布的 tag（如 `v0.11.7`），同步到 Gitee 镜像（软件内更新优先从 Gitee 下载）。工作流使用仓库的 `GITEE_TOKEN` secret。也可在本机运行：

```powershell
powershell -ExecutionPolicy Bypass -File scripts/publish-gitee.ps1
```

脚本把该版本的提交推到 Gitee 的 main 并推 tag，建同名发行版，附件在内存里从 GitHub 下载、按发布说明校验 SHA256 后上传，最后按软件内更新的方式匿名核对。令牌放在 `~/.gitee_token` 或环境变量 `GITEE_TOKEN`（Gitee 私人令牌，勾选 projects），只放在请求头里。

Windows 发布包（两个 CommBox 程序、两个 VirtualCOM 程序、说明文档与 SHA256SUMS）由 `scripts/build-release.ps1` 生成，版本号从源码常量读取：

```powershell
powershell -ExecutionPolicy Bypass -File scripts/build-release.ps1
```

脚本要求工作区干净且 HEAD 落在 `v<版本>` 标签上，逐个校验 PE 头、构建来源 commit、版本资源和压缩包内容。改版本号时同时改各目录的 `versioninfo.json` 并重新生成 `.syso`（`go run github.com/josephspurrier/goversioninfo/cmd/goversioninfo@v1.5.0 -64 -o rsrc_windows_amd64.syso versioninfo.json`，新版 goversioninfo 生成的文件大一倍），漏改会有测试报错。

本机需要减小 Windows 下载包时，可在生成完整 ZIP 后执行（CI 已自动执行）：

```powershell
powershell -ExecutionPolicy Bypass -File scripts/compress-windows.ps1 -SourceArchive build/CommBox-<版本>-Windows-x64.zip
```

脚本使用支持 7zip / LZMA2 的 `tar.exe`，在原 ZIP 旁生成完整 `.7z`，以及仅含 `CommBox.exe`、使用说明和校验清单的 `-GUI.zip` / `-GUI.7z`。只使用主界面时可选 GUI 包；需要命令行或创建 VirtualCOM 端口时选完整包。脚本核对源包清单，并逐文件验证新包解压后的 SHA256。此操作减小下载体积，解压后的 EXE 大小不变；沿用现有编译参数，不剥离符号或给 EXE 加壳。

```bash
# 命令行(多平台,纯 Go);发布 Linux amd64
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
  -ldflags='-s -w -X main.version=<版本>' -o commbox-linux-amd64 ./apps/linux

# Windows 桌面版(可交叉编译)
# 不要加 -s:剥符号的 GUI 程序在装了 360 的机器上会被当成加壳投放器隔离,
# 只用 -w 去掉调试信息,体积约减 25%
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath \
  -ldflags='-H windowsgui -w' -o build/windows/CommBox.exe ./apps/windows

# macOS 桌面版(需在 macOS 上用 CGo 构建;按芯片分别出包,-s -w 瘦身)
# 对每个 ARCH ∈ {arm64(M 芯片), amd64(Intel)}：
for ARCH in arm64 amd64; do
  APP="build/$ARCH/CommBox.app"
  mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
  cp resources/Info.plist "$APP/Contents/Info.plist"
  cp resources/CommBox.icns "$APP/Contents/Resources/CommBox.icns"
  CGO_ENABLED=1 GOARCH=$ARCH go build -trimpath -ldflags='-s -w' -o "$APP/Contents/MacOS/CommBox" ./apps/macos
  codesign --force --deep --sign - "$APP"
  # 直接分发软件：打成 dmg(双击挂载即用,拖入 Applications),无需解压
  ln -sf /Applications "build/$ARCH/Applications"
  NAME=$([ "$ARCH" = arm64 ] && echo AppleSilicon || echo Intel)
  hdiutil create -volname CommBox -srcfolder "build/$ARCH" -ov -format UDZO "CommBox-<版本>-macOS-$NAME.dmg"
done
```

运行测试:`go test ./...`

## 开源协议与署名说明

本项目采用 [MIT License](LICENSE) 开源，版权归 **xiaolengWangWang** 所有。

你可以自由使用、修改或分发本项目，但请务必：

1. 保留 `LICENSE` 文件及原版权声明（`Copyright (c) 2026 xiaolengWangWang`）；
2. 在衍生项目、二次开发或改名发布时，请在 README 或软件“关于”页面注明原项目出处：
   `基于 [serial-tool](https://github.com/xiaolengWangWang/serial-tool) 修改`
