# 产品资源打包

## 自动应用范围

使用 `go run ./cmd/desktun-build` 构建发布包时，产品资源自动应用到程序，不再只提供旁置图标：

| 平台 | 资源应用方式 |
| --- | --- |
| Windows | GUI 和权限助手的 PE `.rsrc` 段内嵌图标、文件版本、产品版本、产品名称、发布者、文件说明、内部名称和原始文件名 |
| macOS | `.app/Contents/Info.plist` 中写入品牌名称、标识符及版本，`Resources/DeskTun.icns` 提供应用图标 |
| Linux | 生成带名称、中英文说明和产品版本的 `.desktop` 文件，安装时注册桌面入口和图标；运行中的 GUI/托盘仍使用同源图标 |

Linux 使用桌面环境的标准入口与图标文件，不把 Windows PE 资源机制套用到 ELF 可执行文件。macOS 的 Finder 图标由 `.app` 包提供，不是给裸 Mach-O 文件附加 ICO。

产品名称、发布者、应用标识与说明维护在 `internal/branding/product.go`；产品版本仍以 `internal/model/model.go` 的 `Version` 为准。产品资源生成工具只参与构建，不链接进 GUI 或权限助手。

## Windows 细节

- EXE 和安装器使用同一套绿色 DeskTun 图标。ICO 包含 16、32、48、64、128、256 像素六种尺寸；运行时 PNG、ICO 与 macOS ICNS 都由同一图标实现生成。
- 图标组使用 Wails 原生窗口加载的资源 ID `3`，文件图标与运行中的窗口图标保持同源。
- 版本资源提供英文和简体中文文件说明。GUI 与助手有各自的文件说明和原始文件名，产品名称、发布者和产品版本一致。
- GUI 的 Windows 子系统仍为 GUI；助手仍保留控制台入口，以支持 `--version`、`--check` 和 `--recover`。
- 应用清单使用 `asInvoker`，不让普通 GUI 启动时自动请求管理员权限，也不改变助手现有的显式授权与安全检查。GUI 声明逐显示器 DPI 支持。
- 安装器、开始菜单和桌面快捷方式从 `desktun.exe` 读取应用图标；旁置 `DeskTun.ico` 仍用于编译安装器图标。

Windows 构建先把 Go 模块文件、程序源码及已构建前端复制到临时构建目录，在该副本内生成对应 amd64/arm64 的 `.syso` 后编译。模块路径、发布标签和符号剥离参数保持不变；临时副本不进入发布包，成功或失败退出时均清理。这样不会污染开发源码，也不会让不同目标的资源文件混入后续构建。

## 使用

```powershell
go run ./cmd/desktun-build --target windows-amd64 --installer
```

已准备前端和核心时，可以复用它们：

```powershell
go run ./cmd/desktun-build --skip-frontend --target windows-amd64 --core resources/core --installer
```

Windows 安装器仍需 Inno Setup。其他平台使用对应的 `--target`；原生安装器只能在相应系统构建。直接 `go build ./cmd/desktun` 不经过资源生成步骤，属于不带发布文件资源的开发构建。

## 验证

```powershell
go test -count=1 ./internal/branding ./cmd/desktun-build
```

回归测试实际交叉编译四个小型 PE 程序：Windows amd64/arm64 各一个 GUI 和助手，读取编译后的 `.rsrc` 检查图标、产品信息、清单、目标架构与子系统；另检查多尺寸 ICO、元数据模板和源目录无资源残留。

Windows 解压发布 ZIP 后，可独立读取系统识别的产品信息：

```powershell
(Get-Item .\desktun.exe).VersionInfo |
    Format-List ProductName, ProductVersion, FileVersion, FileDescription, CompanyName, OriginalFilename
(Get-Item .\desktun-helper.exe).VersionInfo |
    Format-List ProductName, ProductVersion, FileVersion, FileDescription, CompanyName, OriginalFilename
```

图标和产品信息不等同于代码签名。Windows Authenticode、macOS Developer ID 与公证仍需正式发布环境完成；跨平台编译也不替代原生安装和网络验收。
