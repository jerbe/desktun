# 验证记录

验证日期：2026 年 12 月 8 日。此文件区分实际执行结果与仍需原生系统的发布验收。

## 已执行结果

环境为 Windows 10 Pro 19045 x64、Go 1.26.3、Node.js 22.23.4、Chrome 与 WebView2。产品安装基线仍为 Windows 11，不能把本机开发 GUI 冒烟检查视为 Windows 11 干净安装验收。

| 检查 | 结果 | 边界 |
| --- | --- | --- |
| `go test -count=1 ./...` | 通过 | 实际执行 Windows 测试；不修改系统路由/DNS |
| `go vet ./...` | 通过 | 本地静态检查 |
| Linux amd64 / macOS arm64 的 `go vet -tags purego,gtk3 ./...` | 通过 | 交叉目标类型和测试代码检查，不执行外平台测试 |
| `npm test` | 12 项通过 | Vue 业务交互与数据格式；助手未就绪的提示、连接限制及取消/恢复可用性；绿色版提示与连接 |
| `npm run build` | 通过 | TypeScript 类型检查及生产资源生成 |
| `npm run test:e2e` | 2 项通过 | 配置 CRUD、设置、主题、导航、窄窗口、预览禁止系统操作 |
| `npm run test:bridge` | 1 项通过 | 非 preview：真实 Go/Wails 绑定新增、导出、删除；显示助手错误并限制未就绪连接；临时配置，测试后清理 |
| `npm audit --omit=dev --audit-level=high` | 0 个漏洞 | 仅生产 npm 依赖审计，不等同于全项目安全审计 |
| Windows `DESKTUN_NATIVE_READ_TEST=1` | 通过 | 默认路由、IPv4/IPv6 DNS 来源、网卡计数器、令牌 ACL 与所有者；标准 Program Files 安装保护校验，只读 |
| Windows 子进程 Job 崩溃测试 | 通过 | 终止测试助手后模拟核心随 Job 退出；没有启动 TUN |
| Windows 开发 GUI 启动 / `--stop-and-exit` | 通过 | WebView2 创建、嵌入资源载入、第二实例通知退出；未做桌面像素级验收 |
| Windows PowerShell 5.1 安装脚本 | 语法与只读路径校验通过 | UTF-8 BOM 兼容；未在本机安装 DeskTun |
| Linux/macOS 安装与打包脚本 | Bash 语法通过 | 不等同于在对应系统执行安装 |
| 跨平台 ZIP 可执行权限回归 | 通过 | 即使在 Windows 构建，Unix GUI、helper、核心、安装脚本仍写入 0755 ZIP 属性 |
| Windows x64 Setup 编译 | 通过 | Inno Setup 7.1.1；未签名、未执行安装 |
| 跨平台开发产物 | 已生成 | Windows amd64 的 Setup/绿色 ZIP、Linux amd64 与 macOS arm64/amd64 的 ZIP；外平台为交叉构建 |
| 生产标签 `go test` / `go vet` | 通过 | `production,purego,gtk3`；构建参数回归覆盖三平台 GUI/helper |
| 生产模式真实 Wails 绑定 | 通过 | 剥离符号后配置 CRUD 正常；运行时 `Debug=false`；忽略不可达开发服务器变量 |
| 六种目标组合生产编译 / `go vet` | 通过 | Windows/Linux/macOS 的 amd64/arm64；外平台仅编译和静态检查 |
| 产品图标与文件信息回归 | 通过 | 实际编译 Windows amd64/arm64 的 GUI/helper PE，检查嵌入图标、版本、清单、架构和子系统；检查 macOS/Linux 元数据模板 |
| Windows 绿色模式回归 | 通过 | 格式选择、独立配置目录、固定清单、全部特权资源同大小篡改拒绝、脚本转义、UTF-16 编码、PowerShell 5.1 语法与有界复制；未执行真实 UAC 或网络接管 |
| Windows 绿色助手隔离集成 | 3 项通过 | 显式启用后仅在临时目录执行实际 PowerShell 暂存/ACL/哈希/清理；有效资源运行无网络操作的测试助手，篡改源文件和普通用户可写缓存均拒绝；不调用真实 UAC 或网络助手 |
| Windows 助手状态目录安全初始化 | 通过 | 隔离目录验证创建即受保护、修复管理员所有的空旧目录、保留非空恢复记录、保留安全日志、拒绝文件及重解析点；不降低安装资源或 IPC 安全检查 |
| Windows DNS 原生脚本回归 | 9 个场景通过 | 6 个自动/固定、未激活 IPv6 与服务器列表解析场景；3 个按地址族恢复命令与退出码场景；使用真实 PowerShell 和模拟系统命令，不修改主机网络 |
| Windows 既有配置真实隧道 | 通过 | 使用现有绿色版配置、实际打包助手与 tun2socks/Wintun，经系统路由访问两个 HTTPS 站点均为 HTTP 200；断开后核对网络基线；终端已提权，不代表标准用户 UAC 验收 |
| Windows 真实核心异常恢复 | 通过 | 再次连接后仅终止本次助手所属且路径验证匹配的真实 tun2socks 进程；助手检测异常并自动恢复全部基线网络设置，退出后日志为空、配置不变 |

本次二进制优化将 GUI 缩小 15.73%–16.92%，权限助手缩小 30.33%–31.56%，tun2socks/Wintun 不变。百分比基于原有四个发布 ZIP 中的真实二进制，不以未剥离的开发构建充当基线，详见 `binary-size.md`。

默认 Go、前端及浏览器测试使用本地 SOCKS5/TLS 测试端点或内存网络驱动，不接管工作机网络。本次另按用户明确要求，以既有配置执行了实际 Windows TUN、全局分流路由与 DNS 接管和恢复，结果单独记录于下节。桌面截图自动化 helper 在当前会话不可用，因此 GUI 冒烟检查只记录启动日志与退出结果；界面截图来自已执行的浏览器测试。

本机未安装支持 Go race 的 C 编译器，未执行本地 `-race`。Linux 父进程死亡信号测试、macOS 守护管道和平台代码已纳入测试/构建，但外平台测试尚未原生执行。CI 文件已配置，不代表 GitHub Actions 已运行。

## Windows 既有配置真实网络验证

本次在上述 Windows 10 主机上执行，不等同于 Windows 11、其他系统或不同代理的验收。测试前备份原可执行文件，保存配置 SHA-256、67 条活动路由、18 项生效 DNS 状态及 42 项网卡 IPv4/IPv6 DNS 注册表状态。配置文件始终只读，不改写代理、DNS 模式、绕过规则或系统凭据。

真实测试通过绿色版 EXE 的资源预检后，使用生产暂存脚本将实际打包助手、核心与 Wintun 校验后暂存于系统 Program Files，通过带令牌认证的真实 IPC 连接、查询状态与断开，不使用模拟网络驱动。当前终端已提权，未测试普通用户的交互式 UAC 同意窗口，也未声称以桌面自动化点击了 GUI 按钮。

首次复现助手启动失败，定位到 ProgramData 新目录继承普通用户写权限而被自身校验拒绝。修复后已能建立真实隧道；随后在断开验证中发现未激活 IPv6 的 DNS 所有权误判，以及自动 DNS 恢复跨地址族清空原有 IPv4 固定 DNS，均已修复。原有未完成事务已通过修复后的助手恢复，并在继续测试前与原始网络基线核对。

正常连接复测时间为本地时间 2026-12-08 16:56:32–16:58:00。既有 SOCKS5 TCP 检测延迟为 2 ms；真实 TUN 连接后，明确禁用 HTTP 环境代理的客户端通过普通系统路由访问 example.com 和 www.google.com，HTTPS 均返回 HTTP 200，并完整读取响应；保持连接至少 10 秒后流量计数持续有效。随后正常断开、助手及核心退出，原配置哈希、全部基线路由、生效 DNS 与固定/自动 DNS 注册表状态一致，恢复日志为空，无残留助手或核心进程。

第二轮复测时间为本地时间 2026-12-08 16:58:45–17:00:10。再次使用同一配置连接，两站 HTTPS 再次返回 HTTP 200，流量统计正常；16:59:42 仅终止路径、父助手进程和 IPC 会话均验证匹配的本次 tun2socks 核心。助手自动进入 restoring，17:00:10 完成网络回滚，并保留预期的“tun2socks 核心异常退出”失败原因。检查确认全部原始路由、两种地址族的生效 DNS 与注册表 DNS、配置哈希均一致，恢复日志为空，助手与核心均已退出；此处 failed 是受控核心退出后的预期产品状态，而非测试失败。

本次既有 SOCKS5 配置的 UDP ASSOCIATE 握手未通过，状态返回 UDP=false，真实核心日志为“UDP ASSOCIATE: address type not supported”。tun2socks 2.7.0 本身实现了 SOCKS5 UDP 转发；此结果说明本次 UDP 请求被上游拒绝，不能据此断言 tun2socks 不支持 UDP，或上游软件根本没有 UDP 实现。还需核对上游的 UDP 配置与协议兼容性，并验证 relay 的实际双向数据传输。本次仅确认 TCP/HTTPS 与经代理 TCP 的 DoH 可用，不把它记录为 UDP 转发通过。

## 自动化范围

此次复审修复增加了多站点降级判定、TCP 与 HTTPS 状态区分、按记录集保留 DNSSEC 签名以及 Windows 发布中断回滚测试。构造缺失 ZIP 与占用 ZIP 场景，分别验证生成不完整时保留旧发布，以及第二个产物替换失败后恢复旧包和清单。通过现有 Windows 隧道执行新版只读探测，`google.com:443` 的 IPv4 HTTPS 通过、IPv6 在 TLS 阶段超时，Cloudflare 和 Quad9 复核确认同一地址族故障。这项探测不启动新的网络会话。

Windows 双发行成品的只读检查：实际运行安装版与绿色版 EXE 的只读诊断，分别识别为 installed/portable；绿色包无需安装即可通过核心与助手资源预检，默认配置路径位于程序旁的 data。对解压测试副本中的助手执行同大小篡改后，成品 GUI 内嵌清单拒绝该资源；随后已还原测试副本。上述只读检查和临时目录隔离集成本身不创建系统缓存或修改主机网络；本次另外执行的实际受保护暂存、Wintun 加载及网络接管结果见上一节。标准用户 UAC 与三平台完整矩阵仍属原生验收门槛。

- Go：配置原子替换与秘密剔除、SOCKS5 认证与取消、DoH 代理路径与 TLS 验证、IPC 认证、资源校验、路由规划、事务中断恢复、幂等回滚、外部改动保留、日志脱敏与缓冲上限、配置管理业务。
- 可靠性：连接已提交时取消仍发送 stop 并继续监控助手、RPC 取消及时关闭传输、密码更新使用新凭据引用避免回取旧密码、异常配置残留清理、同网段代理使用直连路由、其他 VPN 的精确前缀冲突检测。
- 前端：流量和时间格式、空配置交互、保存失败、连接中重复操作、显示助手实际错误而不被核心错误遮盖、未就绪时仍可管理配置及请求取消/断开/恢复。
- 浏览器：新增/编辑/删除配置、网络设置、主题切换、导航、窄窗口与界面截图。
- Windows 原生只读：默认路由发现、按地址族读取 DNS 自动/固定来源、网卡计数器、令牌所有者和 ACL、系统 Program Files 的受保护目录检查。安装 ACL 允许系统、管理员与 TrustedInstaller 维护，拒绝普通用户写入；TrustedInstaller 不加入令牌文件的信任范围。
- 构建：Windows、Linux、macOS 的 GUI 与助手；交叉编译不等于原生网络实测。

## 需要专用系统执行的验收

以下尚未覆盖的检查仍需要专用系统执行；本机既有配置的 Windows TCP/HTTPS 与 DNS 恢复实测不能替代这些矩阵：

- 三平台管理员授权、TUN 创建、TCP/UDP 实际转发与双栈路由选路。
- 三平台系统 DNS 生效、DNS 服务冲突、多网卡与其他 VPN 并存。
- 休眠唤醒、切换 Wi-Fi/DHCP、核心崩溃、GUI/助手强制退出、断电后恢复。
- 干净系统安装/升级/卸载、标准用户授权、Windows ARM64 与 macOS Intel/Apple Silicon 的原生运行。
- Windows Authenticode、Apple Developer ID 签名与公证及终端系统信任验证。

这些项目是公开发布门槛，不能以当前的单元测试或编译结果替代。当前构建应作为开发验证版使用。

## 复现

```powershell
$env:GOPROXY='https://goproxy.cn,direct'
go test -count=1 ./...
go vet ./...
$env:DESKTUN_NATIVE_READ_TEST='1'
go test -v ./internal/network ./internal/secure
Remove-Item Env:DESKTUN_NATIVE_READ_TEST
# 仅在已提权的测试终端显式运行；所有写入均限制在测试临时目录。
$env:DESKTUN_PORTABLE_BOOTSTRAP_TEST='1'
go test -count=1 -v ./internal/portable
Remove-Item Env:DESKTUN_PORTABLE_BOOTSTRAP_TEST
cd frontend
npm ci
npm test
npm run build
$env:PLAYWRIGHT_CHROME='C:\Program Files\Google\Chrome\Application\chrome.exe'
npm run test:e2e
npm run test:bridge
```

无现成 Chrome 时先运行 `npx playwright install chromium`，不设置 `PLAYWRIGHT_CHROME`。Linux 构建与测试 GUI 使用 `-tags purego,gtk3`。源码资源通过 `go run ./cmd/desktun-assets --source` 准备；`go run ./cmd/desktun-build --skip-frontend --core resources/core --format both` 在 Windows 生成 Setup 和绿色 ZIP，需可用的 `ISCC`。不传 `--format` 时 Windows 仅生成绿色 ZIP，不需要 Inno Setup。
