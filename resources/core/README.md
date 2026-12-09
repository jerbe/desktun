# 核心资源

执行 `go run ./cmd/desktun-assets` 下载固定版本 tun2socks，并校验发布压缩包 SHA256。

Windows 同时下载官方 Wintun DLL。构建脚本将此目录复制到 GUI 与权限助手旁边的 `core` 目录。

正式安装使用受保护目录，助手在启动核心前验证文件权限、平台、架构和 SHA256 清单。
