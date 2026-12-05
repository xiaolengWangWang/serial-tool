# CommBox v1.0.0 — Windows x64 正式发布

## 发布范围

- Windows x64：CommBox GUI、CommBox CLI、VirtualCOM GUI、VirtualCOM CLI。
- 提供完整 ZIP、完整 7Z、GUI ZIP、GUI 7Z 及 SHA256 校验清单。
- 本次 GitHub Release 仅发布 Windows x64 产物。

## 本版变更

- Windows 调试工作台采用紧凑字体与布局，保留主要通信调试操作。
- 增加 HTTP 调试入口、暂停/恢复报文显示及调试快捷键。
- 统一串口打开错误包装，保留底层错误原因。
- 报文表模型独立，改善历史记录淘汰性能。
- Windows 原生 7-Zip 压缩及中文文件名校验。
- CI 增加 Windows 原生 GUI 测试、Linux Race 测试和版本资源检查。

## 自动化验收

- Windows：`go vet ./...`、`go test -count=1 ./...`。
- Linux：`go vet ./...`、`go test -race -count=1 ./...`。
- Windows ZIP 内每个文件 SHA256 与清单一致。
- 完整 7Z、GUI ZIP、GUI 7Z 已生成，并通过逐文件完整性校验。
- Windows 构建校验 CommBox 版本资源、VirtualCOM 固定依赖版本及干净源码提交。

## 已知验收边界

- 自动化多分辨率碰撞检测目前重点覆盖 Windows 主工作台、通信模式、AI 面板、筛选面板和长报文下拉框；HTTP 工作台、历史分析、连接管理、工具箱、使用手册等二级窗口尚未完成同等覆盖的全量 DPI 碰撞验收。
- USB/串口适配器、蓝牙设备及现场长时间高速通信需要真实硬件和现场环境验证；GitHub Runner 不代表完成了这些现场验收。
- 本次发布范围不包含 macOS、Linux 或 Android 正式安装包。
