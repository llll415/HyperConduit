# HyperConduit

> **本分支为实验性的 Velocity 适配版。** 尚未完成完整实机链路验收，请先在测试环境使用；不代表 NeoForge 主线的发布状态。

> **声明**
>
> - **个人自娱自乐项目**：本项目纯属个人的奇思妙想，做出来自己玩玩和验证思路。非严肃工业级产品，不喜勿喷。
> - HyperConduit 是一个仍在验证中的 **Vibe Coding** 项目，不是经过完整安全审计或大规模生产验证的网络产品。请先在可控环境测试，并建议保留原版 TCP 共存。
> - **尚未经过真实公网验证**：本项目尚未在跨运营商、跨境、晚高峰或运营商 QoS 等复杂公网环境中进行实测。不同网络对 UDP 的策略差异很大，**不保证抗 QoS、抗丢包、吞吐、延迟或游戏体验会有任何改善**；在某些网络上甚至可能更差。
> - `Brutal` 是一种偏激进的发包策略：确认率下降时会提高发送速率来补偿丢包（当前实现最多为目标速率的 1.25 倍）。错误设置带宽、共享网络使用，或遇到运营商对 UDP/异常流量的限制时，可能影响同网络中的其他业务，也可能触发限速、丢包或阻断。使用者应自行承担相应网络风险。
> - **1.0.0 底层重构说明**：旧版 `v0.1.1` 是纯 Java 手写的 “QUIC-like / Brutal-like” 传输。`1.0.0` 改为随 Mod 打包的定制 Hysteria 2 `core/` + `apernet/quic-go` 程序，使用真正的 RFC 9000 QUIC / HTTP/3 / TLS 1.3，以及 Hysteria 2 的 Brutal / BBR / Reno 拥塞控制。它不兼容 `v0.1.1` 的配置和协议；因为针对 Minecraft 固定目标做了裁剪，也不能与原版 Hysteria 2 的通用代理互通。

**HyperConduit** 是面向 **Minecraft 1.21.1 NeoForge** 的双端传输 Mod：客户端和服务端都启用后，Minecraft 的联机数据改走一条 **QUIC 隧道**，并可选用 **BBR**、**Brutal** 或 **Reno** 拥塞控制。设计目的是在高丢包、跨网等较差的线路上，尝试获得比单条 TCP 更好的体验。

登录、正版验证、白名单、封禁等游戏逻辑仍由原版 Minecraft 处理。HyperConduit 只改变数据在两端之间的传输方式。

## 当前状态

| 项目 | 状态 |
| --- | --- |
| 局域网联机、NeoForge / Youer 专用服连接 | 已在 Windows 上实测 |
| 公网联机、恶劣网络下与原版 TCP 的效果对比 | **未测试** |
| Linux / macOS 运行 | **未实机运行**，只做过交叉编译和文件校验 |
| 长期稳定性、多人同时连接的限额隔离、SRV / IPv6 实际连接 | 未系统测试 |
| 更多 Mod / 插件组合 | 未系统测试 |

具体测过的项目见文末“测试记录”。

## 它是什么，不是什么

- 默认关闭。关闭时连接方式与原版完全相同。
- 隧道需要**客户端和服务端都安装并启用**。服务端可以同时保留原版 TCP，没装 Mod 的玩家照常加入。
- 玩家仍然在服务器列表里填写原来的 `地址:端口`，不需要域名、证书或手动运行后台程序（隧道程序已打包在 Mod 里，由 Mod 自动启动）。
- 它不是通用代理，也不会绕过原版的登录与验证。
- 它**不保证**改善网络。UDP 被限速或封锁的线路上，它可能更差，甚至连不上；隧道失败时**不会**自动改走 TCP。

客户端目前只支持 NeoForge，Fabric 尚未实现。`feature/velocity` 分支另提供 Velocity 服务端插件，见下文；它不替代客户端 Mod。

### Velocity 插件（feature/velocity）

Velocity 适配复用现有隧道程序，链路为：

```text
NeoForge HC 客户端 → QUIC → HC 隧道程序 → TCP + Proxy Protocol v2 → Velocity → 后端服
```

- 插件通过 Velocity 公开 API 获取游戏监听地址和端口，UDP 使用相同的绑定地址和端口号；TCP 转发目标直接指向 Velocity，通配监听地址转换为对应的本机回环地址。不修改 Velocity 原生 TCP 网络、登录、认证或切服逻辑。
- **前置插件：PacketEvents 2.14.0**（官方 Velocity 构建，GPL-3.0）。把 `packetevents-velocity-2.14.0.jar` 和 HyperConduit 插件一起放进 `plugins/`。HyperConduit 在插件元数据中声明依赖 `packetevents`，只在编译期调用其公开 API，不复制、不打包其代码。
  - 下载：`https://github.com/retrooper/packetevents/releases/download/v2.14.0/packetevents-velocity-2.14.0.jar`
  - 官方发布资产 SHA-256：`0772f64b51aaf79132c76bb1503707ea0d35433713d5312e67401eaa599d271b`
  - 编译使用 Maven 构件 `com.github.retrooper:packetevents-api:2.14.0`，CodeMC 校验 SHA-256：`cf1afcfd1ccffba5108b3227918f1d8d4d0f10fc6b654901cff42d0070e427ca`
  - 旧版 `VPacketEvents-1.2.0.jar` 是旧的桥接/打包插件，不是独立的 PacketEvents 2.14.0，不满足本插件的 API 要求，部署前应替换。
- 管理员需要在 `velocity.toml` 中启用 `[advanced]` 下的 `haproxy-protocol = true`，并自行配置后端 modern forwarding。插件不会自动修改 Velocity 配置。
- HC 使用游戏端口的 UDP；如果 Velocity 的 GS4 Query 也使用同一 UDP 端口，需要关闭 Query 或将其改到其他端口，避免端口占用冲突。
- **Proxy Protocol v2 不是认证协议。** 必须通过监听地址、防火墙或安全组保护 Velocity TCP 入口，只允许可信转发端访问，否则可能被伪造玩家来源 IP。启用该功能的监听不能被当作普通 Minecraft TCP 入口直接使用。
- `disableVanillaTcp` 在 Velocity 上**不适用、没有作用**；插件不会关闭 Velocity TCP 监听。`tcpAllowed` 始终为 `true`，它只描述“Velocity 的 TCP 监听仍然开放”这一结构事实，不是访问控制策略，也不能据此宣称“仅隧道”部署已经安全生效。
- 前置 FRP 的 UDP Proxy Protocol v2 输入直接复用 v1.1.0 实现，默认关闭；它与向 Velocity 发送的 TCP Proxy Protocol v2 输出是两个独立方向。
- Velocity 没有配置 GUI，使用配置文件、控制台和管理员命令管理。持久身份和受保护的临时启动配置由现有运行时管理。
- 状态响应通过 PacketEvents 的公开 API 在完整状态 JSON 上附加 `hyperconduit` 字段，复用与 NeoForge 相同的五字段协议 `2`。其他 JSON 字段保持不变；附加失败时原状态响应照常返回。字段值来自隧道程序的运行配置快照，不读取磁盘上尚未应用的修改。
- 玩家与隧道的关联优先使用 PacketEvents 暴露的底层 Netty channel 的真实 TCP 对端地址，与隧道程序遥测中的本地 TCP 端点做完整 `IP:端口` 精确匹配；不会只按玩家公网 IP 猜测。启用 Proxy Protocol v2 输出时，Velocity 的逻辑远端地址可能已被改写为玩家地址，因此不会用它回退关联。无法唯一匹配时显示“未知”，不会把未识别连接当作原版 TCP；遥测不可用时显示“指标暂不可用/未知”，不会用 `0` 代替。
- `watch` 每秒输出一次，按玩家 UUID 或控制台去重；玩家退出、失去 `hyperconduit.admin` 权限或代理关闭时自动清理。

Velocity 4.3.1-45 已实测 HC 进服，包括启用 Zstd 并由 agent 跳过原版 Zlib 的连接。认证模式、切服、FRP 和普通 TCP 等组合未做完整验收。

构建使用 `./gradlew :velocity:check`，插件产物为 `velocity/build/libs/hyperconduit-velocity-<版本>.jar`，放入 Velocity 的 `plugins/`。需要 Java 21、Velocity API 3.4.0 和 PacketEvents 2.14.0；其他版本尚未验证。插件默认不启用：创建或编辑 `plugins/hyperconduit/config.json`，填入 `{"enabled":true}`，同时按上述要求开启 Velocity 的协议头接收，再重启代理。向 Velocity 的协议头输出默认开启；FRP 输入仍默认关闭。配置文件不存在时读取默认值，命令首次保存时会生成文件。

管理员权限节点为 `hyperconduit.admin`，控制台可直接使用：

```text
hyperconduit status
hyperconduit watch
hyperconduit watch stop
hyperconduit tunnel status
hyperconduit tunnel restart
hyperconduit tunnel config [配置项] [值]
hyperconduit tunnel proxyprotocol on|off
hyperconduit tunnel proxyprotocol input|output on|off
```

`status` 与 `watch` 使用与 NeoForge 主线相同的配置行、每玩家隧道行和总计行结构。Velocity 没有单人世界的内存连接，也无法证明未匹配玩家使用的是原版 TCP，因此总计行只显示“隧道”和“未识别”，不伪造“原版 TCP”计数。

其中不带方向的 `proxyprotocol on|off` 与主线一致，控制 FRP 输入。可配置带宽、拥塞控制、口令、禁用 Brutal、超时、连接上限、可信来源及协议头输入/输出；`enabled` 与无效的 `disableVanillaTcp` 通过文件管理。配置修改直接读盘并原子保存，不自动重启；`restart` 会断开 HC 隧道连接，但不操作其他 TCP 连接。未运行时 `restart` 不会启动隧道程序，首次启用或启动失败后的恢复需要重启代理。口令查询不回显原文，但通过命令输入口令仍可能被 Velocity 或其他插件记录，建议直接编辑配置文件。

### 隧道压缩与可选 Java agent

压缩默认关闭。`hyperconduit tunnel config` 可设置 `compressionAlgorithm`、`compressionPreset` 和 `compressionMinBytes`，重启隧道程序后生效。上下行跟随主机；客户端需支持所选算法及预设。状态命令可查看实际协商结果、压缩率、QUIC RTT P95 和本端编解码 P95。

使用 `./gradlew :velocity:build :velocity-agent:build` 构建插件和独立 agent。agent 不放入 `plugins/`，通过 JVM 参数加载，例如 `java -javaagent:hyperconduit-velocity-agent-1.3.0.jar -jar velocity.jar`。Velocity 4.3.1-45（Java 25）已通过离线字节码校验，并使用带扩展帧支持的 NeoForge 客户端实测进服。客户端包应从 NeoForge 主线构建。

Agent 只对已通过回环登记且实际协商到压缩的 HC 连接跳过 Velocity 的 `Set Compression`，不依赖 TCP Proxy Protocol v2 输出。普通 TCP、Kanzi L0、未挂 agent 或未通过登记验证的连接仍使用 Velocity 原有的压缩设置。Velocity 到后端的压缩不受影响。

### Java agent 的压缩决策

- Agent 在 Velocity 启动时加载。登录压缩注入点和本机回环登记通道就绪后，插件将控制端口和进程随机密钥传给隧道程序。
- Go 在转发游戏数据前登记已协商到压缩的回环 TCP 连接。Agent 使用 HMAC-SHA256 校验带随机挑战的登记请求，在登录时按实际 TCP 两端地址和端口匹配并消费登记。Proxy Protocol v2 输出只传递来源地址。
- 标记通过后，agent 在登录阶段让这条连接跳过整个 `Set Compression` 分支：不发送启用包，也不安装原版 Zlib 编解码器。没有通过校验的连接继续使用原阈值。
- 跳过 Zlib 后，未压缩的 Minecraft 包可能超过原版 21 位帧上限。NeoForge 主线的扩展帧 Mixin 只对 HC 客户端下行接受四字节帧长度，上限 **8 MiB**；普通 TCP 保持原版。Go 隧道仍按最多 64 KiB 的独立块压缩字节流。当前 agent 不协商客户端是否支持扩展帧，部署时需先更新参与连接的 HC 客户端，否则旧端收到超长帧会断开。

## 安装与使用

### 安装

客户端和服务端都需要 **Minecraft 1.21.1 + NeoForge** 和 **Java 21**。把同一版本的 `hyperconduit-neoforge-<版本>.jar` 放进各自的 `mods/` 目录。

### 启用

- **客户端**：多人游戏界面 → 左上角 `HyperConduit…` → 打开 `启用 HyperConduit` → 保存。
- **局域网主机**：单人世界中打开“对局域网开放”界面 → 左上角 `HyperConduit 主机设置…` → 打开 `启用 HyperConduit` → 保存，然后开放局域网。
- **专用服务端**：编辑服务端目录下的 `config/hyperconduit-hy2.json`，把 `enabled` 设为 `true`，重启服务端。文件不存在时，最小内容是：

  ```json
  {
    "enabled": true
  }
  ```

  文件已存在时，只改需要的字段。

第一次使用建议保持默认：带宽 `0 / 0`、拥塞控制 `BBR`、口令留空。能正常联机后，再按线路情况调整。

设置不会影响已经建立的连接：客户端在下一次连接时生效；局域网主机需要退出当前世界，重新进入并开放局域网；专用服需要重启。

### 放行 UDP

隧道走 **UDP**，端口号与游戏端口相同。游戏端口是 `25565` 时，需要在服务器防火墙或安全组中放行 `UDP 25565`。从外网加入时，路由器端口映射或内网穿透也必须转发 UDP；只转发 TCP 无法使用隧道。

放行后，玩家照常填写服务器的 `地址:端口` 加入即可。

### 服务端的两种模式

- **共存（默认）**：同一个端口号上同时提供原版 TCP 和 HyperConduit UDP。
- **仅隧道**（开启 `禁止原版 TCP`）：不再对外提供原版 TCP，只接受隧道连接。此模式下服务端必须使用固定端口号（不能设为 `0` 让系统随机分配），局域网开放时端口号为 `0` 则无法启动隧道监听。

> 如果希望所有玩家都必须通过口令验证，需要使用仅隧道模式。共存模式下口令只保护隧道入口，不保护原版 TCP。

## 拥塞控制

| 模式 | 如何得到 | 说明 |
| --- | --- | --- |
| **BBR**（默认） | 带宽填 `0`，拥塞控制选 `BBR` | 根据带宽和 RTT 的估计调整发送速率。 |
| **Reno** | 带宽填 `0`，拥塞控制选 `Reno` | 传统的、基于丢包反馈的算法，可用于对照。 |
| **Brutal** | 客户端某个方向填写大于 `0` 的带宽，且主机没有禁用 Brutal | 按填写的目标速率发送，确认率下降时提高速率补偿丢包。 |

我没有对这三种模式做过对比测试，所以这里不推荐哪一种更好。需要强调的只有一点：Brutal 不会自己探测线路容量，目标值是你填的，填得超过真实容量会加重拥塞。

### 带宽怎么填

设置界面的 **发送 Mbps** / **接收 Mbps** 对应配置文件的 `upMbps` / `downMbps`，范围 `0–1000000`。

**客户端**：字面意思——"发送"是客户端发出数据包的目标速率，"接收"是客户端接收数据包的目标速率。哪个方向大于 `0`，哪个方向就启用 Brutal。

**服务端**：同样是字面意思——"发送"限制服务端向**单个玩家**发包的 Brutal 目标，"接收"限制**单个玩家**向服务端发包的 Brutal 目标；`0` 表示不限制。这不是全服总带宽，也不影响 BBR 和 Reno。

**速率协商**：以"服务端 → 客户端"（玩家下载游戏数据）为例，这个方向由服务端负责发包，实际 Brutal 速率取 **客户端 `接收`** 与 **服务端 `发送`**（非 0 时）中的较小值。反之亦然。

| 方向 | 发包方 | 启用 Brutal 的条件 | Brutal 目标速率 |
| --- | --- | --- | --- |
| 服务端 → 客户端 | 服务端 | 客户端 `接收` > 0 | 客户端 `接收` 与服务端 `发送`（非 0 时）中较小者 |
| 客户端 → 服务端 | 客户端 | 客户端 `发送` > 0 | 客户端 `发送` 与服务端 `接收`（非 0 时）中较小者 |

例如客户端 `发送 10 / 接收 20`，主机 `发送 5 / 接收 3`：服务端向玩家发送的目标是 `5 Mbps`，玩家向服务端发送的目标是 `3 Mbps`。

**`禁用 Brutal`**（仅主机生效）：忽略客户端声明的带宽，双方都使用各自设置的 `BBR` 或 `Reno`。连接仍然会建立，它只是拥塞控制的选择，不是拒绝连接的开关。

Brutal 的“目标速率”是协商后的基础值，丢包补偿可能让实际发送速率高于它。

## 连接时会发生什么

### 服务器列表标记

启用后，多人游戏列表里原版信号图标左侧会出现一个 `HC` 标记，鼠标悬停可以看到：服务器是否启用了 HyperConduit、是否允许原版 TCP、Brutal 是否被禁用、是否需要口令。

显示“未声明”或“未知”，只表示这次没有取得有效声明（可能没装 Mod、查询超时、被防火墙拦截，或声明无效），**不能据此认为对方没装 Mod**。

### 连接前的确认

点击加入时，Mod 会先快速检查服务器（最长约 6 秒）。只有在探测到以下两种配置冲突时，才会弹窗询问：

1. **你启用了 HyperConduit，但服务器明确声明未启用，并允许原版 TCP**：询问是否本次改用原版 TCP。
2. **你没有启用，但服务器明确声明禁止原版 TCP**：询问是否本次启用隧道连接。

选择只对**这一次连接**有效，不会修改设置，也不会被记住。无法判断时，直接按你当前的设置连接，不询问。

选择原版 TCP 时，这次连接不使用隧道的身份校验和口令保护。选择隧道后如果失败（超时、口令错误、身份变化等），会显示带 `[HyperConduit]` 的中文错误，不会自动改走 TCP。

## 配置文件

下方是 **NeoForge 主线**客户端和服务端的配置示例，文件位于各自游戏目录的 `config/hyperconduit-hy2.json`。Velocity 插件使用 `plugins/hyperconduit/config.json`，不使用 `modVersion`，也不支持 JSON 注释。

```json
{
  "modVersion": "1.3.0",
  "enabled": false,
  "upMbps": 0,
  "downMbps": 0,
  "congestion": "bbr",
  "disableBrutal": false,
  "disableVanillaTcp": false,
  "compressionAlgorithm": "none",
  "compressionPreset": "fast",
  "compressionMinBytes": 64,
  "clientToken": "",
  "serverToken": "",
  "connectTimeoutMs": 5000,
  "maxConnections": 64,
  "proxyProtocolV2": false,
  "proxyProtocolTrustedSources": ["127.0.0.1/32", "::1/128"]
}
```

| 字段 | 含义 |
| --- | --- |
| `modVersion` | 最后写入配置的 HyperConduit 版本，由 Mod 自动填写。 |
| `enabled` | 是否启用 HyperConduit。 |
| `upMbps` / `downMbps` | 带宽声明或限制，见上文。 |
| `congestion` | 不使用 Brutal 时的拥塞控制：`bbr` 或 `reno`。 |
| `disableBrutal` | 仅主机生效：双方都不使用 Brutal。 |
| `disableVanillaTcp` | 仅主机生效：仅隧道模式。 |
| `compressionAlgorithm` | 仅主机生效：`none`（默认关闭）、`zstd`、`lz4`、`s2`、`lzma2`、`brotli` 或 `kanzi`。后四种是实验性算法。 |
| `compressionPreset` | 仅主机生效：上下行使用同一预设。可用值见下表。 |
| `compressionMinBytes` | 仅主机生效：小于此大小的隧道数据块不尝试压缩。范围 `0–65536` 字节，默认 `64`；`0` 表示不按大小跳过。 |
| `clientToken` / `serverToken` | 可选的访问口令。 |
| `connectTimeoutMs` | 建立隧道、连接后端的超时，`100–120000` 毫秒。 |
| `maxConnections` | 隧道连接数上限，`1–4096`。 |
| `proxyProtocolV2` | 主机是否接收 Proxy Protocol v2，默认关闭，重启隧道程序后生效。 |
| `proxyProtocolTrustedSources` | 可信转发端的 IP/CIDR 数组，最多 128 条；开启接收支持时不能为空。 |

压缩配置在重启隧道后生效，只影响通过 HC 隧道连接的玩家。手动指定算法时，将 `compressionPreset` 一并设为对应的档位：

| `compressionAlgorithm` | `compressionPreset` | 默认预设 |
| --- | --- | --- |
| `zstd` | `fast`、`balanced`、`better`、`best` | `fast` |
| `lz4` | `fast`、`hc1`–`hc9` | `fast` |
| `s2`（实验性） | `fast`、`better`、`best` | `fast` |
| `lzma2`（实验性） | `fast`、`better`。`better` 处理重复数据时，单块编码可能耗时数秒。 | `fast` |
| `brotli`（实验性） | `q0`–`q11` | `q5` |
| `kanzi`（实验性） | `l0`–`l9`。`l0` 不压缩；`l8`、`l9` 的内存分配开销较高。 | `l3` |

启用隧道压缩时，上行和下行均使用主机的设置。客户端不支持主机所选算法或预设时，隧道连接会被拒绝。服务器列表的 HC 探测显示主机声明的算法和预设；旧端没有提供压缩信息时显示「未声明」。实际使用的算法和预设以连接后的状态为准。

NeoForge 主线启动时，无版本号或旧版本的有效配置会保留原有设置，并用当前版本重新保存。内容无效的配置会用默认配置覆盖，并在日志中提示。由更新版本写入的配置会报错并保留原文件。

## 口令与身份信任

### 访问口令

默认不需要口令。主机填写 `serverToken` 后，客户端必须在 `clientToken` 中填写相同的口令才能建立隧道。口令只能使用可打印 ASCII 字符，最长 1024 个，首尾不能有空白。

设置界面不显示已保存的口令：留空保存表示保持原值，点击 `清除客户端口令` / `清除服务器口令` 再保存才会清除。

### 首次信任与身份变化

- 服务端第一次启用隧道时，自动生成长期身份，保存在 `config/hyperconduit/server-identity.json`。**文件含私钥，请勿泄露。** 迁移服务器时请一并保留，否则玩家会看到“身份已变更”。
- 客户端第一次成功连接某个 `地址:端口` 后，记住该服务器的公钥指纹（TOFU，首次使用即信任），保存在 `config/hyperconduit/known-servers.json`。记录以你在服务器列表中**填写的** `地址:端口` 为键。
- 之后同一个地址出现不同的身份时，连接会被拦截，提示“服务器身份已变更”。请先向服主确认是否更换了服务器，再到 `HyperConduit… → 已信任服务器…` 删除旧记录，下次连接会重新信任。
- TOFU 无法防止“第一次就连到了冒充的服务器”。已保存的指纹可以在 `已信任服务器…` 中选中条目查看。服务器列表的探测结果不能作为身份证明，也不会写入信任记录。

## 状态与命令

本节示例来自 NeoForge 主线。Velocity 的命令权限和玩家统计见上方 Velocity 插件一节。

客户端按 `F3`，或执行 `/hyperconduit status`：

```text
[HyperConduit] 隧道已连接
传输：上行 0.02 Mbps | 下行 1.52 Mbps | 发送 BBR
延迟：QUIC RTT 15 ms | P95 25 ms
隧道压缩：Zstd（快速）
压缩率：上行 127.1% | 下行 18.1%
编解码 P95：本端压缩 0.42 ms | 本端解压 0.08 ms
```

未使用隧道时显示 `[未使用隧道]` 或 `[已禁用]`。

服务端控制台或 OP 权限等级 2 的管理员可以执行：

```text
/hyperconduit status
/hyperconduit watch
/hyperconduit watch <玩家>
/hyperconduit watch stop
```

服务端状态示例：

```text
[HyperConduit] 服务端
策略：已启用 | Brutal 禁用 | 原版 TCP 允许 | 隧道压缩：Zstd（快速）
连接：隧道 1 | 原版 TCP 0
[PlayerName] 隧道 Zstd（快速） | 源 203.0.113.5
  传输：上行 0.02 Mbps | 下行 1.52 Mbps | 发送 BBR
  延迟：QUIC RTT 15 ms | P95 25 ms
  压缩率：上行 127.1% | 下行 18.1%
  编解码 P95：本端压缩 0.42 ms（128 样本） | 本端解压 0.08 ms（32 样本）
```

- `watch` 约每秒输出一次。指定玩家时只输出该玩家的状态，使用 `watch stop` 停止。局域网房主执行 `status` 时显示主机状态；策略取自实际运行配置，连接数只统计远程玩家。
- 上行是玩家到主机，下行是主机到玩家。控制器名称是本端实际使用的发送控制器。传输速率来自 QUIC 连接统计，包含协议开销和重传，不含外层 UDP/IP 报头。
- `QUIC RTT` 是平滑往返时间。`P95` 按最近 60 秒内定期观察到的最新 RTT 变化计算，连续未变化的值不重复计入。样本不足时显示“采样中”。
- 压缩率是分帧后字节数除以压缩前字节数，包含压缩帧头。低于 100% 表示节省，高于 100% 表示增加。
- `编解码 P95` 只计本端编解码耗时，不含网络读写。发送和接收各保留最近 128 次样本；各满 8 次才显示对应的 P95。原始块不计入解压耗时；尝试压缩后回退的块仍计入压缩耗时。命令输出附带样本数。

### 隧道程序管理

管理员可使用以下命令管理本服启动的隧道程序：

```text
/hyperconduit tunnel status
/hyperconduit tunnel restart
/hyperconduit tunnel config
/hyperconduit tunnel config <配置项>
/hyperconduit tunnel config <配置项> <值>
/hyperconduit tunnel proxyprotocol on|off
```

`status` 显示进程状态、PID、运行时间、工作集内存、CPU 和实际生效的 Proxy Protocol v2 开关。启用压缩时还显示算法、预设和最小压缩块大小。CPU 按全部可用逻辑处理器占满为 100% 统计；无法获取的指标显示“不可用”。

配置命令支持 `upMbps`、`downMbps`、`congestion`、`disableBrutal`、`compressionAlgorithm`、`compressionPreset`、`compressionMinBytes`、`serverToken`、`connectTimeoutMs`、`maxConnections`、`proxyProtocolV2` 和 `proxyProtocolTrustedSources`。可信来源用逗号分隔的 IP/CIDR 设置；口令和可信来源可使用 `clear` 清空，但接收支持开启时不能清空可信来源。口令查询不显示明文，但输入命令仍可能被服务端或插件记录。

修改只保存，不自动重启。`restart` 从磁盘读取并校验新配置后重启隧道程序，会断开所有 HyperConduit 玩家，原版 TCP 连接不受影响；未运行时只提示，不启动。`disableVanillaTcp` 等 Java 监听设置仍需重启 Minecraft 服务端。

配置不再使用全局内存缓存：打开界面和执行配置命令时读盘，连接和进程启动后保留各自的配置快照。界面保存前检查外部修改，检测到冲突时拒绝覆盖。

### FRP 与 Proxy Protocol v2

`proxyProtocolV2` 默认关闭。开启前先将 FRP 转发端连接 HC 时的来源 IP/CIDR 填入 `proxyProtocolTrustedSources`（最多 128 条，不支持域名或信任全部地址），再执行重启命令应用。

此功能只作用于 HC 的 UDP/QUIC 入口，不为原版 TCP 增加协议头解析。仅接受可信转发来源的数据，新转发会话必须提供合法的 Proxy Protocol v2 头部；普通 QUIC 直连不能接入。它同时兼容逐包带头，以及新版 FRP 的首包带头、后续按已建立地址映射接收的方式。回复仍经 FRP 返回，不直接发送给声明的玩家地址。

Proxy Protocol v2 本身不提供身份认证，应配合回环/私网绑定和防火墙限制转发来源。首包丢失、地址映射失效或隧道程序重启后，需要 FRP 重新建立转发会话并发送带头首包。异常数据仅写入限频日志，包含实际来源、可解析的未验证声明地址及拒绝原因，不发送到聊天。

以上 FRP 输入能力已有构建和自动化测试覆盖，但真实 FRP 转发链路仍未联调，不能视为已通过下方历史测试记录。

## 已知限制

- 没有做过公网与性能测试，不能给出任何"提升多少"的数字。
- 隧道失败不会自动回退到 TCP，需要玩家自己改设置，或使用连接前确认中的"本次使用原版 TCP"。
- 客户端每次联机、服务端每个监听器都会启动一个本机子进程。安全软件阻止它运行时，会提示"无法启动隧道进程"。
- 兼容性只验证过原生 NeoForge 专用服和基于 Paper 的 Youer。如果第三方插件绕过 Minecraft 的 `Connection`，直接读取底层 Netty 通道地址，看到的会是 `127.0.0.1`，不是玩家真实地址。
- 双方需要使用互相兼容的版本。目前没有版本号校验，建议两端使用同一个 jar。
- 对外声明反映实际运行的监听策略。如果服务端安装了多端口监听类 Mod 且不同监听器的口令或 Brutal 策略不一致，对外声明会变成"未知"。
- Velocity 适配尚未在真实代理上完成进服、认证、切服和 FRP 联调；PacketEvents 状态扩展、玩家-隧道精确关联与 watch 清理只有单元测试和构建校验。
- Velocity 需要单独安装 PacketEvents 2.14.0；旧版 `VPacketEvents-1.2.0.jar` 不兼容。完全缺少 `packetevents` 插件时，Velocity 会因插件元数据依赖拒绝加载 HyperConduit；已安装但 API 不兼容或未初始化时，插件仍可加载，状态命令可用，但玩家会显示为“未知”，状态 JSON 不附加 `hyperconduit` 字段。
- Velocity 无法关闭原版 TCP 监听，`disableVanillaTcp` 无效；`tcpAllowed` 始终为 `true`，它不是访问控制或“仅隧道”安全策略的证明。
- 玩家-隧道关联依赖隧道程序遥测中的 TCP 桥接端点字段。旧版隧道程序二进制不提供该字段，关联会显示“未知”；插件不会退回按公网 IP 猜测。

## 测试记录

已在 Windows 上完成的局域网联机和专用服测试：

- 局域网主机开放、加入、退出重进，以及退出世界后隧道关闭、重新开放；
- 共存模式下原版 TCP 与隧道连接，仅隧道模式下的入口限制；
- BBR / Reno、双向 Brutal 目标协商、主机的每连接上限与禁用 Brutal；
- 口令成功与失败、首次信任、身份变化被拒绝，以及删除信任后重新连接；
- 服务器列表的能力标记与原版延迟显示、两种单次传输选择、在线指标与连接分类；
- NeoForge 专用服的共存连接与在线状态；Youer 专用服的共存、仅隧道连接，以及 `status`、重复 `watch`、`watch stop`。
- Velocity 插件：命令路由、状态行与未知/指标不可用语义、PacketEvents 状态 JSON 保留其他字段、玩家-隧道精确端点匹配、watch 去重/退出/权限/关服清理的单元测试；构建与 jar 内容校验。未在真实 Velocity 上运行。

这些是功能验证，不是效果对比。

---

# 技术说明

以下内容面向想了解实现的读者。

## 1. Java 与 Go 的分工

Java 部分负责 Minecraft 集成、界面和子进程的生命周期。Go 部分（`hyperconduit-tunnel`）负责 QUIC/TLS、HY2 协商、可选口令鉴权和固定目标转发。

```text
Minecraft Client (Netty Channel)
    ↕ 127.0.0.1 临时 TCP 端口
hyperconduit-tunnel（客户端）
    ↕ QUIC / HTTP/3 / TLS 1.3，经 UDP
hyperconduit-tunnel（服务端）
    ↕ 127.0.0.1 临时 TCP 端口 + HCMETA01 前言
Minecraft Server (Netty ServerBootstrap)
```

HTTP/3 只用于鉴权和能力查询。游戏字节流使用 HY2 的 TCP 请求帧，一条 Minecraft TCP 连接对应一条 QUIC stream。

- **客户端（`ConnectionClientMixin`、`ClientTunnelInitializer`）**：启用时，每次联机启动一个 `hyperconduit-tunnel client --managed` 子进程，待它报告本机回环端口后，才把 Netty 的 TCP 连接指向该端口；连接关闭时一并结束子进程。解析之前的原始 `地址:端口` 由 `ServerNameResolverMixin` 记录，用于保持握手包中的主机名，并作为 TOFU 的键。
- **服务端（`ServerConnectionListenerMixin`）**：用 `@Group(min = 1, max = 1)` 同时适配原生 NeoForge 的 `startTcpServerListener` 与 Youer（Paper）的 `bind(SocketAddress)`。共存模式保留原版 TCP 绑定，并另建一个绑定在 `127.0.0.1` 随机端口的私有后端（显式开启 `AUTO_READ`）；仅隧道模式只创建私有后端，再监听同号 UDP。每个监听器对应一个服务端子进程。
- **桥接握手头（Bridge Preamble，`BridgeInitializer`）**：监听器启动时生成 32 字节随机值，编码为 64 位十六进制的 `bridgeToken`。服务端子进程在向私有后端转发每条流之前，先写入魔数 `HCMETA01`、4 字节长度和 JSON 元数据 `{token, peer, connectionId, streamId}`。Java 以恒定时间比较校验通过后，才把 QUIC 层观测到的真实客户端地址放入 `TunnelAttributes.PEER`，并在 `Connection.channelActive` 中使用。
- **生命周期与私有配置**：子进程通过标准输入接收控制指令，父 JVM 退出导致标准输入 EOF 时子进程自行退出。每次启动的私有配置位于 `config/hyperconduit/launch/`，只对当前用户可访问（POSIX `0600` / Windows 专属 ACL）；正常关闭时由 Java 删除，父进程被强杀时可能残留当次文件，但不会被后续启动复用。
- **程序提取**：隧道程序按平台打包在 jar 中，启动前提取到 `config/hyperconduit/bin/`，按清单校验 SHA-256 后才执行。

### 隧道压缩

- **压缩协商**：加密连接内的 HTTP/3 认证请求携带客户端支持的算法和预设，主机在认证成功后返回本次设置。TCP 代理流在连接后端前确认算法和预设。主机关闭压缩时沿用原有字节流；客户端不支持主机要求的压缩时，连接会被拒绝。
- **压缩分帧**：每条 QUIC 代理流双向独立处理，每块最多 64 KiB，不为凑块等待。低于阈值、跳过压缩或压完没有变小的块按原始块发送，仍有分帧开销。接收端校验帧类型、载荷长度和解压后的长度。这里的块是 Go 隧道读取的字节块，不对应单个 Minecraft 包。
- **原版 Zlib**：压缩协商成功后，Go 通过私有桥接前言 `HCMETA01` 把该流的压缩信息交给 NeoForge。Java 验证前言后，仅对该连接跳过登录阶段的 `Set Compression`，不发送启用包，也不安装 Zlib 编解码器。普通 TCP 和未协商压缩的隧道仍使用原版设置。
- **加密与构建**：隧道压缩在 QUIC 加密前执行。如果 Minecraft 自身已加密，Go 隧道看到的仍是 Minecraft 密文，通常难以继续压缩。编解码由 Go 隧道程序执行，随五平台无 CGO 构建分发。

## 2. Hysteria 2 core 的裁剪

`sidecar/hy2-core` 基于官方 Hysteria 2 `core/` 定制，保留标准 QUIC、HTTP/3 鉴权和原生拥塞控制，并收紧了非 Minecraft 场景：

- **固定目标**：没有 SOCKS/HTTP 入口，也没有通用出站。服务端只接受固定服务标识 `minecraft:0` 的请求，并转发到启动时指定的后端；在 Mod 中，后端是 Java 创建的本机私有监听器。
- **移除的功能**：应用层 UDP 转发与分片、请求嗅探与改写、可配置伪装（Masquerade）、Chrome 指纹模拟、自动重连封装。
- **帧收紧**：TCP 请求、响应帧里保留 padding 长度字段，但写入端固定为 `0`、读取端拒绝非零值；HTTP/3 鉴权头也不再发送随机填充。因此两端必须使用兼容的版本，也不与原版 Hysteria 2 互通。
- **不自动重连、不回退 TCP**：隧道失败直接报错。

## 3. 带宽协商与 Brutal

协商沿用 Hysteria 2 的 HTTP/3 鉴权头 `Hysteria-CC-RX`，请求与响应中的含义不同：

- 请求中是**客户端的接收带宽**（`downMbps`），供服务端决定向客户端发送的目标；
- 响应中是**服务端的接收带宽上限**（`downMbps`），供客户端决定向服务端发送的目标；
- 服务端开启 `disableBrutal` 时，会忽略请求值，并在响应中要求客户端也忽略自己的声明，双方按各自的 `congestion` 使用 BBR 或 Reno。

两端的 `0` 含义不同：客户端的 `0` 表示该方向不请求 Brutal，服务端的 `0` 表示不限制、不会关闭 Brutal。内部单位为字节/秒，即 `Mbps × 1,000,000 ÷ 8`。

Brutal 的窗口与发送速率为：

```text
              bps × sRTT × 2
cwnd     = ───────────────────
                  ackRate

                 bps
paceRate = ───────────
              ackRate
```

`bps` 是协商出的目标（字节/秒），`sRTT` 是平滑 RTT（秒），`cwnd` 以字节计，尚无 RTT 样本时使用初始值，并且不小于一个数据报。`BrutalSender` 用 5 个一秒的时间槽统计近期的确认包与丢失包：样本不足 50 时 `ackRate = 1`，达到 50 后按确认比例计算，下限 `0.8`。所以当前实现的 pacing 速率最多是目标的 `1.25` 倍，由令牌桶 `Pacer` 控制突发和发送间隔。这是 pacing 速率的上限，不是任意短时间窗口内包含全部网络开销的线速上限。

## 4. 能力发现与连接前检查

服务器的基础能力声明（协议版本 `2`）有五个字段：

```json
{
  "protocol": 2,
  "enabled": true,
  "tcpAllowed": true,
  "disableBrutal": false,
  "tokenRequired": false
}
```

- **来源一**：`StatusPacketMixin` 把当前存活监听器的声明加入原版状态 JSON 顶层的 `hyperconduit` 字段。声明由 `CapabilityListenerRegistry` 按实际存活的对外 TCP 与子进程汇总，不读取尚未应用的新配置。
- **来源二**：列表探测没有拿到有效声明时，客户端用复用的 `hyperconduit-tunnel probe` 进程，通过 HTTP/3 向 `https://hyperconduit/capability` 发起只读 GET。查询会建立 QUIC/TLS 连接，每条连接最多查询一次，不做口令鉴权，也不向后端服务发起连接。
- **连接前检查（`TransportDiscovery`）**：总截止 6 秒。先通过 TCP 查询原版状态（连接、读取超时各 1.2 秒）；拿到有效声明就判断是否需要询问，拿到状态但没有声明则按当前设置连接；只有 TCP 状态查询失败时，才再尝试 UDP 的 `probe`。
- **压缩扩展**：原版状态将压缩信息放在独立的顶层 `hyperconduitCompression` 字段。HTTP/3 探测只有在客户端明确请求压缩信息时才附带该信息，因此旧端仍能读取基础声明。
- 这些查询**不发送口令、不写入信任记录，也不对照已保存的公钥**，结果只用于显示和询问。真正的隧道连接另行执行身份与口令验证。

## 5. 身份与 TOFU

- **服务端身份**：首次使用时生成 ECDSA P-256 密钥与自签名证书。证书有效期 365 天，到期前 30 天内用同一私钥续签，因此公钥指纹不变。
- **客户端信任**：以公钥 **SPKI SHA-256** 指纹为信任锚点，跨进程写入由文件锁保护。只有 TLS 握手证明对方持有该私钥、**并且**口令鉴权通过之后，才写入首次信任；已有记录与当前指纹不一致时，以 `identity_changed` 中止。
- **口令**：通过 HY2 鉴权头在加密的 QUIC 连接内传递，不出现在命令行中。

## 6. 实时指标

Java 在子进程就绪后开启 `observe`，Go 侧每秒从标准输出推送一行 `stats`（最多 128 条活动连接、256 条桥接端点，单行不超过 64 KiB）。指标来自实际的 QUIC 统计和本端发送控制器，不是根据游戏流量推算的。

- Java 用单调序号与时间戳计算两次采样的字节差，得到速率。首帧、超过 3.5 秒间隔后的恢复帧、计数回退时显示 `速率待采样`；超过 3.5 秒没有新帧则显示 `指标暂不可用`。
- 服务端通过 `TunnelAttributes.CONNECTION_ID` 把玩家通道对应到所属监听器的 QUIC 连接；客户端进程只有一条 QUIC 连接。
- `stats` 还包含已建立 TCP 桥接的 `connectionId`、`streamId`、本地 TCP 端点和 QUIC 对端。字段仍是严格 schema：未知、重复或越界的端点会让整帧指标失效，但不会中断隧道。Velocity 插件用本地端点与 PacketEvents 底层 channel 的真实 TCP 对端做精确匹配；无法唯一匹配时不显示为隧道，也不猜测原版 TCP。
- 异常的统计数据只会让指标失效，不会中断游戏连接；子进程退出或受管控制协议出错则可能中断连接。

## 7. 平台与构建

jar 默认包含以下五个平台的无 CGO 程序（`io/hyperconduit/sidecar/bin/<平台>/`），不含 `windows-arm64` 和 32 位系统：

| 平台 | 验证状态 |
| --- | --- |
| `windows-amd64` | 自动回归通过；局域网联机及 NeoForge / Youer 专用服已实测 |
| `linux-amd64` / `linux-arm64` | 已交叉编译，并检查 ELF 头、提取与 SHA-256；**未在对应系统上实际运行** |
| `darwin-amd64` / `darwin-arm64` | 已交叉编译，并检查 Mach-O 头、提取与 SHA-256；**未在 macOS 上实际运行** |

仓库结构：

- `sidecar/`：独立的 Go module，包含 `hyperconduit-tunnel`、配置、身份、信任、探测等模块；`sidecar/hy2-core/` 是通过本地 `replace` 引用的定制传输核心。
- `:sidecar-runtime`：二进制提取与校验、私有临时配置、子进程生命周期、桥接前言校验、指标解析。
- `:velocity`：Velocity 插件、代理配置、状态探测和管理命令。
- `:velocity-agent`：单独分发的 Java agent，按连接跳过 Velocity 原版压缩。

本分支只构建 Velocity 插件和 agent。NeoForge 客户端及服务端 Mod 从 `HyperConduit-hy2core` 主线构建。

构建需要 **JDK 21** 和 **Go 1.26**（默认使用 `PATH` 中的 `go`，可用 `-PsidecarGo=<路径>` 指定）：

```bash
./gradlew :velocity:build :velocity-agent:build
```

Windows 请使用 `gradlew.bat`。产物：

```text
velocity/build/libs/hyperconduit-velocity-<版本>.jar
velocity-agent/build/libs/hyperconduit-velocity-agent-<版本>.jar
```

## 参考项目与许可

HyperConduit 基于下列开源项目构建或衍生（致谢只说明代码来源和依赖关系，不代表上游作者对本项目的背书）：

- **[Hysteria 2 (`HyNetwork/hysteria`)](https://github.com/HyNetwork/hysteria)**（MIT License, Copyright 2023 Toby）
  - `sidecar/hy2-core/` 派生自官方仓库固定提交 [`fb25dc852ebbc70658e67889f411887a82b7c281`](https://github.com/HyNetwork/hysteria/commit/fb25dc852ebbc70658e67889f411887a82b7c281) 的 `core/` 目录，使用了其 QUIC/HTTP3 鉴权、带宽协商、Brutal/BBR/Reno 拥塞控制与 Pacer 实现。
- **[`apernet/quic-go`](https://github.com/apernet/quic-go)** 及上游 **[`quic-go/quic-go`](https://github.com/quic-go/quic-go)**（MIT License）
  - 提供 QUIC 传输、多路复用流、HTTP/3 与拥塞控制接口。
- **[Go 标准库与 `golang.org/x/*`](https://go.dev/)**（BSD-3-Clause License），以及传递依赖 **[`quic-go/qpack`](https://github.com/quic-go/qpack)**、**[`refraction-networking/utls`](https://github.com/refraction-networking/utls)**（由 `apernet/quic-go` 的 TLS 握手引入）、**[`andybalholm/brotli`](https://github.com/andybalholm/brotli)**。
- **[NeoForge](https://neoforged.net/)**、**[ModDevGradle](https://github.com/neoforged/ModDevGradle)**、**[SpongePowered Mixin](https://github.com/SpongePowered/Mixin)**、**[ParchmentMC](https://parchmentmc.org/)**、**[Netty](https://netty.io/)**、**[Google Gson](https://github.com/google/gson)**，以及测试工具 **[JUnit 5](https://junit.org/junit5/)**、**[OW2 ASM](https://asm.ow2.io/)**、**[`stretchr/testify`](https://github.com/stretchr/testify)**、**[`uber-go/goleak`](https://github.com/uber-go/goleak)**。
- **[`klauspost/compress`](https://github.com/klauspost/compress)**（BSD-3-Clause）提供 Zstd 和 S2 编解码。
- **[`pierrec/lz4/v4`](https://github.com/pierrec/lz4)**（BSD-3-Clause）、**[`ulikunitz/xz`](https://github.com/ulikunitz/xz)**（BSD-3-Clause）、**[`molecule-man/go-brrr`](https://github.com/molecule-man/go-brrr)**（MIT）、**[`flanglet/kanzi-go/v2`](https://github.com/flanglet/kanzi-go)**（Apache-2.0）分别提供 LZ4、LZMA2、Brotli 和 Kanzi 编解码。

本项目以 **MIT** 许可证发布，全文见仓库根目录的 `LICENSE`。内置的 Hysteria 2 core、`apernet/quic-go` 等上游源码与第三方依赖各自遵循其原有许可证，原文随包保存在 jar 内的 `META-INF/hyperconduit-sidecar/`。
