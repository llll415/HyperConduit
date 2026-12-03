# HY2 core 来源

`sidecar/hy2-core/` 源自 [Hysteria 2 官方仓库](https://github.com/HyNetwork/hysteria)固定提交 [`fb25dc852ebbc70658e67889f411887a82b7c281`](https://github.com/HyNetwork/hysteria/commit/fb25dc852ebbc70658e67889f411887a82b7c281) 的 `core/` 目录。原始模块路径为 `github.com/apernet/hysteria/core/v2`；上游使用 MIT 许可证，原文见 [`hy2-core/LICENSE.md`](hy2-core/LICENSE.md)。

HyperConduit 保留 QUIC 传输、HTTP/3 认证及 Brutal、BBR、Reno 拥塞控制，并将 core 用作固定后端的 TCP 代理。主要改动包括移除应用层 UDP 转发、嗅探、伪装和 Chrome 指纹路径，以及接入能力探测、隧道压缩协商和连接指标。TLS 身份管理、本地信任记录、压缩编解码和 Minecraft 桥接由 `sidecar/` 中的隧道程序实现。
