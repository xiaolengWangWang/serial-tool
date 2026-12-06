CommBox（Windows 64 位）

1. 双击 CommBox.exe 运行，无需安装。
2. TCP/UDP 服务端首次监听时，请允许 Windows 防火墙访问。
3. USB 串口需要安装设备厂商提供的 Windows 驱动。
4. SQLite 数据保存在：%AppData%\CommBox\data
5. 当前构建未使用商业代码签名证书，Windows SmartScreen 可能显示未知发布者。

使用帮助：
- 按 F1 或「帮助 → 完整使用手册」打开离线手册，可按章节搜索。
- 包内附带 CommBox使用手册.md，覆盖全部功能及故障排查。
- 「查看 → 视图设置」选择页面内容；AI 输入问题后点击发送，报文可选附带，附件可多选追加。

支持：
- 串口文本/HEX 收发及常用串口参数
- TCP/UDP 客户端与服务端
- 串口服务器双向透明透传
- 接收日志导出、定时发送和独立监控窗口
- 断开时日志写明是本端、服务端还是客户端断的,附断开方式、时长和收发量
- TX/RX/SYS 通信事件统一写入 SQLite v1.6.0；原始报文以 BLOB 保存
- 默认 50 MiB 阈值自动切卷，历史分析支持跨卷查询；封存卷 gzip 归档并生成 SHA-256 清单
- 旧版 serial-data-*.sqlite3 与当前 Schema v2 不兼容；新版不会自动迁移、导入、修改或删除旧文件

VirtualCOM（内置管理及独立工具，v0.2.3）：
1. 在 CommBox 的「工具 → 虚拟串口管理」创建一对端口（例如 COM10 ⇄ COM11），留空自动选择空闲编号。
2. 打开两个 CommBox 窗口，在「串口」模式点刷新，分别连接这一对的一端，即可双向收发。
3. 命令行：VirtualCOM.exe run 创建串口对，CommBox-CLI.exe -list 查看端口，-port COM10 打开。
4. 免驱动端口只传输原始字节。波特率、数据位、校验、停止位及 RTS/DTR 等控制信号不生效，
   连接后状态栏会显示「免驱动」。
5. 管理页支持查看状态及收发量、启停和删除。关闭管理窗口后端口继续工作，退出创建它的 CommBox 时释放。
6. VirtualCOM 需与 CommBox 处于同一用户登录会话；未适配的第三方串口软件仍无法使用这些端口。
7. 也可单独运行 VirtualCOM-GUI.exe 管理端口；两种界面共用同一套代码。

详细说明见 VirtualCOM使用说明.md。

提示：TCP 客户端出现 connection refused，表示目标 IP:端口没有服务端监听。
