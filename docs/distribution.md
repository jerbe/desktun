# 安装版与绿色免安装版

## Windows 打包选择

先生成前端，再按需要选择发行形式：

```powershell
go run ./cmd/desktun-build --target windows-amd64 --format installer
go run ./cmd/desktun-build --target windows-amd64 --format portable
go run ./cmd/desktun-build --target windows-amd64 --format both
```

已准备前端与核心时，可追加 `--skip-frontend --core resources/core`。安装器需要 Windows 上的 Inno Setup 6/7；仅构建绿色包不需要 Inno Setup，也支持交叉构建 Windows amd64/arm64。

Windows 在暂存目录完成本次请求的全部产物和哈希计算，再发布到 `dist`。替换前先检查既有校验清单，遇到无效哈希或重复条目时保留原发布。替换产物期间，`dist/SHA256SUMS` 暂时撤下待替换条目，其他发行包的校验值保持可用。若替换失败，构建器尝试还原原有产物和清单，并保留暂存目录以供恢复。

| 参数 | 本次生成的产物 |
| --- | --- |
| `--format installer` | `DeskTun-0.1.0-windows-amd64-setup.exe` |
| `--format portable` | `DeskTun-0.1.0-windows-amd64.zip`（绿色免安装版） |
| `--format both` | 上述两个产物 |
| Windows 无 `--format` | 默认生成绿色免安装 ZIP |
| Windows `--installer` | `--format installer` 的兼容参数，仅生成 Setup |

Windows 不再生成需要 `install.ps1` 的第三种普通资源 ZIP；两种用户发行包都不要求手动执行安装脚本。免安装 ZIP 文件名不增加 `portable` 字样，但构建参数 `--format portable` 保留。发行形式不通过重命名 ZIP 或外置标记文件切换。构建工具为绿色 GUI 链接独立的运行模式，在临时模块副本中生成并嵌入精确资源清单。`build.json` 和诊断中的 `distribution` 标识发行形式；源码目录不写入构建专用资源清单或 `.syso`。历史同名 ZIP 曾是安装资源包，不能仅凭文件名判断旧包的运行模式。一般构建不会自动删除已有 `dist` 文件，发布时不要混入历史遗留资源包。

## 运行与权限

- 安装版继续使用受保护的安装目录；配置使用系统用户配置目录。
- 绿色版完整解压后直接运行；配置默认使用 EXE 旁的 `data`，`DESKTUN_CONFIG_DIR` 仍可显式覆盖。
- 两种 GUI 使用不同的单实例标识，网络助手仍共享全局互斥锁与恢复事务，不能同时接管网络。
- 绿色版不从可写的解压目录直接提权助手。由系统 PowerShell 接受 UAC，限制模块搜索路径，验证缓存 ACL/所有者/重解析点，将固定资源以有界字节流写入受保护暂存目录，验证固定哈希，再启动助手。
- 原始权限助手、核心清单、tun2socks 和 Wintun 都由 GUI 内嵌的 SHA-256 固定；不能用修改外置清单的方式替换核心。内嵌清单不证明发行来源，正式发布仍需签名与可信下载渠道。
- 临时资源使用内容标识和准备锁隔离，并在正常退出后尽力清理；不安装服务、开始菜单项或卸载注册项。恢复记录和可能残留的缓存不保证零痕迹，不可在未恢复网络时删除事务。
- 不增加 ExecutionPolicy 绕过参数，不提升 WebView/整个 GUI；受系统策略阻止时使用安装版。

两种格式均保留生产构建标签、符号剥离、产品图标与版本信息，且不重复嵌入整个核心二进制，不使用 UPX。

## 范围与验收

当前绿色模式专用于 Windows。macOS/Linux 继续使用现有的原生安装包或需要安装助手的资源 ZIP；对它们请求 `--format portable` 或 `both` 会明确报错，不能将普通 ZIP 宣称为免安装版。

自动化覆盖格式选择、资源清单、全部特权资源的同大小篡改拒绝、脚本数据转义、UTF-16 编码、PowerShell 5.1 语法及有界复制、GUI 提示与配置目录。显式启用的隔离集成仅在测试临时目录验证实际暂存、ACL、哈希和退出清理，运行的测试助手不涉及网络；篡改源文件或使用普通用户可写缓存均被拒绝。真实 UAC、驱动加载、TUN 接管、异常退出清理与恢复仍需在专用 Windows 11 环境验收，不在开发机上修改路由或 DNS 代替验收。
