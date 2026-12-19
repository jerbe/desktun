# DeskTun

DeskTun 定位为桌面隧道管理工具：用户添加 SOCKS5 代理后，可以连接、观察状态、断开连接，并在连接失败或进程异常后恢复网络设置。

## 项目状态

已实现 Go + Wails 3 + Vue 3 桌面应用、权限助手、tun2socks 管理、三平台网络适配与故障恢复。界面默认简体中文，支持浅色和深色主题。

本地 Windows 构建、单元测试、浏览器交互测试与只读网络检查可重复执行。macOS/Linux 的原生网络接管与安装验收、正式签名和公证仍需对应平台执行，详见 [验证记录](docs/validation.md)。

当前产物为 **0.1.0 开发验证版**：Windows x64 Setup/ZIP、Linux x64 ZIP、macOS ARM64/x64 ZIP。未签名安装器和交叉构建包不代表已完成三平台公开发布验收。

## 技术方向

- 核心：tun2socks。
- 技术栈：Go + Wails + Vue + TypeScript。
- 平台：Windows、macOS、Linux 同期支持。

## 功能

- SOCKS5 配置管理、用户名密码认证、实际 TCP 连通性测试与 UDP 能力检查。
- 连接、取消、断开、托盘管理、单实例与核心退出检测。
- 默认仅代理 IPv4，可在网络设置打开“代理 IPv6”以启用双栈代理；关闭时 IPv6 保持系统直连，设置在下次连接生效。
- IPv4/IPv6 路由、物理出口保护、局域网与自定义 IP/CIDR 绕过。
- 本地 DNS 转发，通过 SOCKS5 TCP 访问 DoH；保留系统 DNS 为可选模式。
- 网络变更日志、幂等恢复、应用心跳丢失后的恢复与管理员恢复命令。
- TUN 网卡真实流量统计、有界日志、脱敏诊断、配置导入导出。

## 开发与构建

需要 Go 1.26.3+、Node.js 22.12+ 和 npm。Windows 运行 GUI 需要 WebView2；Linux 基线为 Ubuntu 24.04，运行时需要 GTK 3、WebKitGTK 4.1、polkit 与 systemd-resolved。

在 Windows 上双击仓库根目录的 `package-windows.cmd`，即可构建 Windows x64 安装版和绿色免安装版。脚本按锁文件安装前端依赖并构建页面，产物和 `SHA256SUMS` 写入 `dist`。

```powershell
cd frontend
npm ci
npm run build
cd ..
go test ./...
go run ./cmd/desktun-build --skip-frontend
```

Windows 默认生成 `dist/DeskTun-0.1.0-windows-<arch>.zip`（绿色免安装版）；其他平台资源包位于 `dist/DeskTun-0.1.0-<os>-<arch>.zip`。构建工具默认从固定 Go 模块版本编译 tun2socks，Windows 额外下载并校验官方 Wintun 0.14.1。

```powershell
go run ./cmd/desktun-build --target windows-amd64 --installer
go run ./cmd/desktun-build --target windows-amd64 --format both
go run ./cmd/desktun-build --target linux-amd64 --installer
go run ./cmd/desktun-build --target darwin-arm64 --installer
```

原生安装包需要在对应系统构建。Windows 需要 Inno Setup 6/7，可通过 `ISCC` 环境变量指定编译器；macOS 使用 `pkgbuild`，支持通过环境变量配置签名与公证。跨平台构建 GUI 使用 Wails 的 `purego` 构建标签。

Windows 可用 `--format installer`、`portable`、`both` 选择安装版 Setup、绿色免安装 ZIP 或同时生成两者。绿色包文件名不增加 `portable` 后缀，解压后直接运行，配置保存在程序旁的 `data`；连接时授权并自动准备、校验受保护助手，不需要运行安装脚本。Windows 不再生成需要安装脚本的普通资源 ZIP，默认 ZIP 即绿色版。打包选择、权限边界与清理说明见 [发行模式](docs/distribution.md)。

发布构建自动为 GUI 启用 `production,purego,gtk3` 标签，移除 Wails 开发服务器、开发运行时及默认调试能力；GUI 和权限助手统一使用 `-trimpath` 与 `-ldflags "-s -w"`，不打包符号表和 DWARF 调试信息。tun2socks 源码构建已使用同样的符号剥离参数。不使用 UPX、不修改 Wintun，也不删除恢复逻辑或许可证。需要调试符号时请使用下方的开发构建命令。体积测量与复现步骤见 [二进制体积优化](docs/binary-size.md)。

发布入口也自动应用产品图标与产品信息：Windows GUI/助手 EXE 内嵌多尺寸图标、产品名称、文件说明和版本；macOS `.app` 和 Linux 桌面入口从统一品牌信息生成元数据。Windows 快捷方式直接使用 EXE 内嵌图标，资源生成在临时构建副本中完成，不向源码目录写入 `.syso`。无需额外操作，详见 [产品资源打包](docs/packaging-branding.md)。直接使用下方 `go build` 命令是开发构建，不会生成 Windows 文件资源。

运行开发界面：

```powershell
go build -tags purego,gtk3 -o bin/desktun.exe ./cmd/desktun
./bin/desktun.exe
```

安装版和开发构建实际连接前需要先安装到受保护目录。绿色发行版由 GUI 在授权后自动准备受保护助手；不能只删除安装校验或把开发 EXE 重命名来获得绿色模式。

仅查看网页界面可运行 `npm run dev`，然后访问带 `?preview=1` 的本地页面；预览模式不建立网络连接，配置仅保存在页面内存中。

## 测试

```powershell
go test ./...
go vet ./...
cd frontend
npm test
npm run build
npx playwright install chromium
npm run test:e2e
npm run test:bridge
```

已有 Chrome 时，可通过 `PLAYWRIGHT_CHROME` 指定可执行文件。只读 Windows 原生检查可设置 `DESKTUN_NATIVE_READ_TEST=1` 后运行 `go test ./internal/network ./internal/secure`。Linux 上测试或直接编译 GUI 时使用 `-tags purego,gtk3`，与发布包的 GTK 3 依赖一致。完整的网络测试须在专用测试机或 VM 中进行。

`test:bridge` 自动构建带生产标签和符号剥离的测试专用 Wails server，绑定随机的 127.0.0.1 端口并使用临时配置目录，验证真实 Go/Vue 绑定的新增、导出和删除操作，同时检查调试模式关闭且忽略开发服务器环境变量。该测试不创建 TUN，不启动权限助手，结束后自动清理测试进程和临时文件。

## 核心使用流程

1. 添加 SOCKS5 代理，填写地址、端口及可选认证信息。
2. 连接隧道，查看当前连接阶段、运行状态、流量与日志。
3. 断开连接，恢复本应用修改的路由和 DNS 设置。
4. 连接失败或进程异常后，通过恢复机制清理未完成的网络变更。

## 实施规划

功能范围、权限架构、网络恢复机制、三平台适配及验收标准见 [实施规划](docs/implementation-plan.md)。

安装、使用和故障处理见 [用户指南](docs/user-guide.md)，权限边界与当前实现决策见 [架构说明](docs/architecture.md)。

## 支持项目

如果 DeskTun 对你有帮助，欢迎扫码支持项目开发。

<p align="center">
  <img src="docs/images/donation-wechat.png" alt="收款码一" width="280" />
  <img src="docs/images/donation-payment.jpg" alt="收款码二" width="280" />
</p>
