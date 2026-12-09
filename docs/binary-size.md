# 二进制体积优化

## 构建策略

发布入口为 `go run ./cmd/desktun-build`，不需要额外传递瘦身参数：

- GUI 使用 `production,purego,gtk3`，只编入 Wails 的生产运行时，去掉开发服务器、开发日志和默认开发工具代码路径。
- GUI 和权限助手统一使用 `-trimpath -ldflags "-s -w"`。此前只有 GUI 剥离符号，助手仍携带调试信息。
- Windows 只有 GUI 额外使用 `-H=windowsgui`；助手继续保留命令行入口，支持 `--check` 和 `--recover`。
- 保留 `purego` 交叉构建和 Linux GTK 3/WebKitGTK 4.1 运行基线。
- tun2socks 固定版本源码构建原本已启用 `-s -w`，本次不修改核心或 Wintun。复用核心仍验证版本、目标架构和 SHA256。
- 不引入 UPX，不改动提权边界、IPC、网络恢复、凭据管理、核心进程隔离及许可证。

`-s -w` 的代价是发布二进制不含符号表和 DWARF 调试信息。需要断点调试时，使用 README 中未剥离符号、未启用 `production` 的开发命令，不要用发布包代替调试构建。

## 实测结果

测量使用 Windows x64 主机、Go 1.26.3、相同源码与相同前端资源。优化前取自原有 `0.1.0` 发布 ZIP 内的文件，而不是未剥离的 `bin/` 开发构建；优化后采用发布入口的构建参数。表中为未压缩的实际字节数，减少比例按原始字节计算。

此表记录启用产品资源嵌入前的瘦身结果。后续发布包已加入 EXE 图标、版本与清单资源，会有少量正常增长；当前实际字节数以发布包中的文件为准，构建过程仍保留全部瘦身参数。

| 目标 | 组件 | 优化前 / 字节 | 优化后 / 字节 | 减少 |
| --- | --- | ---: | ---: | ---: |
| Windows amd64 | GUI | 12,375,552 | 10,428,416 | 15.73% |
| Windows amd64 | helper | 11,371,008 | 7,921,664 | 30.33% |
| Linux amd64 | GUI | 11,841,801 | 9,928,969 | 16.15% |
| Linux amd64 | helper | 11,060,438 | 7,618,722 | 31.12% |
| macOS arm64 | GUI | 11,136,130 | 9,251,714 | 16.92% |
| macOS arm64 | helper | 10,430,082 | 7,138,866 | 31.56% |
| macOS amd64 | GUI | 11,635,456 | 9,683,696 | 16.77% |
| macOS amd64 | helper | 11,112,960 | 7,673,712 | 30.95% |

Windows GUI 与助手合计减少 5,396,480 字节，约 5.15 MiB。核心字节保持不变，不把 ZIP 压缩带来的差异算作二进制瘦身。包内文档、构建时间和安装器工具版本会影响最终压缩包大小。

额外编译验证 Windows arm64 与 Linux arm64：GUI 分别为 9,753,088 和 9,437,449 字节，helper 分别为 7,215,616 和 7,078,050 字节。这两个组合没有优化前的发布包基线，不给出缩减比例，也不代表完成原生运行验收。

## 回归与复现

`cmd/desktun-build` 的参数测试覆盖三平台 GUI 和 helper，防止遗漏符号剥离、误删 GTK 3 标签或错误隐藏 Windows 助手的命令行入口。CI 同时检查开发标签和生产标签。

`test:bridge` 使用 `production,server,purego,gtk3` 和 `-s -w` 构建真实 Wails 服务，通过运行时 API 检查 `Debug=false`，并在故意设置不可达的 `FRONTEND_DEVSERVER_URL` 时验证嵌入页面与配置绑定仍然可用。该 server 只用于测试，不进入桌面发布包。

```powershell
go test -count=1 ./cmd/desktun-build
go test -count=1 -tags production,purego,gtk3 ./...
go vet -tags production,purego,gtk3 ./...
cd frontend
npm test
npm run build
npm run test:bridge
cd ..
go run ./cmd/desktun-build --skip-frontend --target windows-amd64 --core resources/core --installer
```

复用核心目录必须匹配目标；没有已准备的核心时省略 `--core`，构建工具会从固定版本源码准备资源。`--installer` 仅在原生系统运行，并需要对应安装器工具。跨平台包可使用相应的 `--target` 而不传 `--installer`。

在 Windows PowerShell 中查看 ZIP 内真实文件大小：

```powershell
Add-Type -AssemblyName System.IO.Compression.FileSystem
$archive = [IO.Compression.ZipFile]::OpenRead((Join-Path $PWD 'dist/DeskTun-0.1.0-windows-amd64.zip'))
try {
    $archive.Entries | Where-Object { $_.Name -match '^(desktun(-helper)?|tun2socks)(\.exe)?$' } |
        Select-Object FullName, Length, CompressedLength
} finally {
    $archive.Dispose()
}
```

体积优化不替代三平台提权连接、故障恢复、安装和签名验收，具体发布边界仍见 `validation.md`。
