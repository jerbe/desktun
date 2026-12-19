# DeskTun 用户指南

## 安装

建议基线：Windows 11 x64、macOS 13+（Intel/Apple Silicon）与 Ubuntu 24.04 x64。其他架构可从源码构建，需单独验证。

### Windows

优先运行 `DeskTun-0.1.0-windows-amd64-setup.exe`。安装目录固定在 Program Files，确保权限助手和核心不能被普通用户替换。GUI 通过开始菜单正常启动，连接时再请求系统授权。

Windows 提供两种发行形式，由用户自行选择：

- **安装版**：运行 `*-setup.exe`，从开始菜单启动；配置保存在 `%APPDATA%\DeskTun`。
- **绿色免安装版**：完整解压 `DeskTun-<版本>-windows-<架构>.zip` 到可写目录，直接启动 `desktun.exe`；文件名不增加 `portable` 字样，不需要运行安装脚本，配置保存在程序旁的 `data` 目录。切换电脑后密码需要重新填写，密码不会随文件夹迁移。

绿色版在连接或恢复网络时请求 UAC，使用系统 PowerShell 自动准备受保护助手，授权窗口可能显示 Windows PowerShell。助手、核心与 Wintun 的 SHA-256 和大小由构建时嵌入 GUI 的清单固定；源文件和受保护副本均校验后才运行。GUI 保持普通用户权限，不注册常驻助手服务。若企业策略禁止 PowerShell，请使用安装版，不要关闭系统策略。

助手运行资源按内容标识暂存到系统 Program Files 下的 `DeskTunPortable\<资源标识>`。正常退出 GUI、助手结束且没有其他活动助手后，会尝试清理本次资源副本；异常退出可能留下受保护缓存，下一次使用前仍需重新校验。缓存根目录、准备锁文件及 `%ProgramData%\DeskTun` 中的恢复记录可能保留，因此“免安装”不等于不需要管理员授权或零系统痕迹。未完成的恢复记录不会被清理。

Windows 现在只分发 Setup 安装版和绿色免安装 ZIP，二者均不要求用户手动执行 `install.ps1`。历史同名 ZIP 曾是需要安装脚本的资源包；若持有旧包，请重新获取本次构建的发行包，不要仅凭文件名判断。当前 ZIP 的 `build.json` 与诊断中的 `distribution` 为 `portable`。不能通过把文件夹命名为 `Program Files`，或把安装版 EXE 手动复制到另一个盘的同名目录，代替安装。

如果提示“权限助手必须安装到 Program Files 下的受保护目录”：

1. 从系统托盘退出当前 DeskTun，关闭解压目录或旧快捷方式启动的实例。
2. 使用安装版时运行 Setup，由安装器部署到系统 Program Files 下的 `DeskTun` 并创建快捷方式；如需免安装，改为完整解压新的 Windows ZIP 免安装版。
3. 安装版从开始菜单启动；绿色版直接运行自身解压目录中的 `desktun.exe`。不要混用两种发行形式的 EXE。连接时只提升助手的权限，GUI 无需以管理员身份运行。

安装版用户配置与凭据不随程序安装目录变化，无需重新添加代理。安装版与绿色版使用独立的配置目录；切换发行形式时，可导出并导入代理配置，密码需要重新填写。不要关闭目录权限检查，或通过提升整个 GUI 的权限绕过错误。界面会在连接前显示助手的具体错误；助手未就绪时仍可管理代理配置、导出诊断和请求网络恢复，但恢复操作本身仍需通过助手的安全校验。

GUI 需要 WebView2 Runtime。若系统尚未安装，请安装微软官方 WebView2 Evergreen Runtime。

### macOS

运行与 CPU 架构匹配的 PKG 安装包。GUI 安装到 Applications，助手安装到 `/Library/PrivilegedHelperTools/com.jerbe.desktun-helper`，核心安装到 `/Library/Application Support/DeskTun/core`。

ZIP 包提供 `sudo bash install.sh` 作为开发分发方式。正式公开分发需完成 Developer ID 签名及 Apple 公证；未签名开发包需按系统提示处理，应用不会自行绕过系统校验。

连接时由系统管理员授权对话框启动受保护助手，不需要让整个 GUI 以 root 身份运行。

### Ubuntu Linux

运行 `sudo apt install ./DeskTun-0.1.0-linux-amd64.deb`，随后从桌面启动器启动。依赖包括 GTK 3、WebKitGTK 4.1、polkit、iproute2 与 systemd-resolved。

ZIP 包可使用 `sudo bash install.sh`，但需要自行安装运行依赖。助手通过 polkit 请求管理员授权，图形会话应具备正常工作的认证代理。

## 添加并测试代理

1. 打开“代理配置”，点击“添加代理”。
2. 填写名称、SOCKS5 主机与端口。主机栏只填 IP 或域名，不包含协议和端口。
3. 需要认证时填写用户名与密码，保存后点击“测试连接”。
4. 测试会通过代理向网络设置中的检查目标建立 TCP 连接，并单独检查 SOCKS5 UDP ASSOCIATE 能力。

UDP 能力检查成功只说明代理接受关联请求，不等同于所有 UDP 目标均可达。TCP 测试失败会保留原网络设置，不创建 TUN。

密码通过操作系统凭据存储保存。若系统服务不可用，应用会在日志中提示密码仅用于本次会话；不会将密码写入配置 JSON。复制与导出配置不复制密码。

## 本地 SOCKS5 的上游保护

使用 `127.0.0.1` 或 `::1` 代理时，打开配置中的“本地代理与出口保护”，填写该本地代理实际使用的远端服务器 IP/CIDR，或确认已在上游软件中将出站绑定到物理网卡。

只绕过本地回环地址不足以保护上游的远端连接。没有明确出口约束时，DeskTun 会拒绝自动接管全局流量。若上游域名解析结果变化，需要更新绕过地址并重新连接。

## 连接与断开

在概览选择配置，点击“连接隧道”，按系统提示授权。界面依次显示授权、检查、准备、启动和验证。默认只检查经过 TUN 的 IPv4；开启“代理 IPv6”后分别检查 IPv4 和 IPv6。443 端口验证证书、TLS 握手和 HTTP 响应。其他端口显示 TCP 建连结果，应用层数据是否可达需用对应协议测试。启用的地址族中至少一个检查通过时显示“已连接”，失败原因会区分 DNS、选路、TCP、TLS 和 HTTP。

连接过程中可以取消。断开时按逆序恢复本次会话的 DNS、路由和地址变更。更改网络设置、修改或删除代理前请先断开。

流量来自 TUN 网卡计数器，接收/发送方向以网卡统计口径展示；数值不是运营商计费流量。计数器暂不可用时不伪造数据。

## DNS 与 IPv6

默认使用本地回环 DNS 服务，经 SOCKS5 TCP 访问指定 DoH 上游，并验证 HTTPS 域名与证书。Bootstrap IP 是经代理访问的上游 IP，不会被用作直连回退。

代理服务器域名在接管网络之前通过原网络解析；这一步是建立代理连接所需的 bootstrap，诊断中会显示所用代理地址。需要避免该解析时可直接填写代理 IP。

默认 DNS 模式需要本地 IPv4/IPv6 的 UDP/TCP 53 端口可用。端口被其他 DNS 服务占用时，应用会停止连接并提示；也可明确选择“保留系统 DNS”，接受该模式原有的解析行为。

Windows 按地址族记录并临时调整活动网卡 DNS，恢复时保留原本的自动获取/固定配置来源。Linux 使用 TUN 链路的 systemd-resolved 路由域，macOS 使用默认出口对应的网络服务。应用自定义 DoH、其他 VPN 的分域 DNS 等仍需在实际环境中验收。

建议使用双栈 HTTPS 域名作为检查目标。若一个地址族的 TLS 握手超时或连接中断，DeskTun 会用 Cloudflare 和 Quad9 的双栈 HTTPS 端点经过隧道复核。两个端点都复现同一地址族故障且另一地址族可用时，代理 DNS 才会过滤该地址族的记录和 HTTPS/SVCB 地址提示。显式请求 DNSSEC 的客户端继续收到完整响应。修复上游后重新连接即可重新检测。

网络设置中的“代理 IPv6”默认关闭（旧配置升级后也默认关闭），此时仅接管 IPv4，IPv6 保持系统路由直连，DNS 保留 IPv6 解析结果，界面显示“IPv6 未启用”。打开并保存后，下次连接同时接管 IPv4 和 IPv6；启用时 IPv6 出口不满足代理端点绕过要求会拒绝连接。开关不会禁用系统 IPv6，也不限制 SOCKS5 服务器自身使用 IPv6 地址。断线时恢复原网络，因此本版本不具备持续阻断直连的防火墙功能。

## 托盘与退出

默认关闭窗口会隐藏到系统托盘并保持连接。从托盘点击“显示 DeskTun”可恢复窗口；选择“退出”会先断开连接并恢复网络。也可在应用设置中将关闭窗口改为断开后退出。

应用每秒与助手同步状态。GUI 异常退出导致心跳中断后，助手约在 25 秒后开始恢复网络；若助手自身被终止，进程生命周期机制会停止核心，但系统路由与 DNS 仍需在下一次启动后运行恢复。

## 网络恢复与诊断

正常失败会自动恢复。在“日志与诊断”中可导出已隐藏认证信息的日志和诊断 JSON，并手动运行“恢复网络设置”。

无法启动 GUI 时，先确保 DeskTun 已完全退出，再使用管理员终端运行：

```text
Windows: "C:\Program Files\DeskTun\desktun-helper.exe" --recover
macOS: sudo /Library/PrivilegedHelperTools/com.jerbe.desktun-helper --recover
Linux: sudo /opt/desktun/desktun-helper --recover
```

只读检查可执行助手的 `--check` 参数。该检查不会创建 TUN 或修改网络。GUI 的 `--diagnostics` 参数打印脱敏诊断，`--stop-and-exit` 请求已有实例断开并退出。

恢复只处理本应用的事务。检测到 DNS 或路由被其他程序改动时，会保留当前值并报告未完成项目，避免覆盖其他 VPN 或用户设置。不要在尚有待恢复事务时直接删除助手状态目录。

## 配置位置与升级

- Windows 用户配置：`%APPDATA%\DeskTun\config.json`；助手恢复日志：`%ProgramData%\DeskTun\journal.json`。
- macOS 用户配置：`~/Library/Application Support/DeskTun/config.json`；恢复日志：`/Library/Application Support/DeskTun/journal.json`。
- Linux 用户配置：`~/.config/DeskTun/config.json`；恢复日志：`/var/lib/desktun/journal.json`。

配置导入会合并代理配置并生成新 ID，不覆盖现有设置；密码需要重新填写。配置文件包含版本号，未知版本会报错并保留原文件。

升级或卸载前从托盘退出 DeskTun。安装脚本会检查活动助手，运行恢复后再替换资源。卸载保留用户配置与凭据，便于之后重新安装。
