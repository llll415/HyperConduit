# 隧道程序第三方软件许可声明

运行依赖用于五个平台的隧道程序；仅用于测试的依赖单独标注。对应版本的许可证和附加许可文件见下表。

在 `sidecar/` 下可用 `go list -deps ./cmd/hyperconduit-tunnel` 核对目标平台的运行依赖。

| 模块 | 版本 | 许可标识 | 许可文件 | 当前构建范围 |
| github.com/andybalholm/brotli | v1.1.0 | MIT | [LICENSE](licenses/github.com/andybalholm/brotli@v1.1.0/LICENSE) | 运行（5 平台）+ core 测试 |
| github.com/apernet/quic-go | v0.63.1-0.20261004180939-a10df75c260c | MIT | [LICENSE](licenses/github.com/apernet/quic-go@v0.63.1-0.20261004180939-a10df75c260c/LICENSE) | 运行（5 平台）+ core 测试 |
| github.com/flanglet/kanzi-go/v2 | v2.6.0 | Apache-2.0 | [LICENSE](licenses/github.com/flanglet/kanzi-go/v2@v2.6.0/LICENSE) | 运行（5 平台） |
| github.com/klauspost/compress | v1.17.9 | BSD-3-Clause | [LICENSE](licenses/github.com/klauspost/compress@v1.17.9/LICENSE)、[internal/snapref/LICENSE](licenses/github.com/klauspost/compress@v1.17.9/internal/snapref/LICENSE)（BSD-3-Clause） | 运行（5 平台）+ core 测试 |
| github.com/molecule-man/go-brrr | v1.3.2-0.20261101111244-7f3bd1ff320b | MIT | [LICENSE](licenses/github.com/molecule-man/go-brrr@v1.3.2-0.20261101111244-7f3bd1ff320b/LICENSE) | 运行（5 平台） |
| github.com/pierrec/lz4/v4 | v4.1.34 | BSD-3-Clause | [LICENSE](licenses/github.com/pierrec/lz4/v4@v4.1.34/LICENSE) | 运行（5 平台）+ core 测试 |
| github.com/quic-go/qpack | v0.6.0 | MIT | [LICENSE.md](licenses/github.com/quic-go/qpack@v0.6.0/LICENSE.md) | 运行（5 平台）+ core 测试 |
| github.com/refraction-networking/utls | v1.8.2 | BSD-3-Clause | [LICENSE](licenses/github.com/refraction-networking/utls@v1.8.2/LICENSE)、[dicttls/LICENSE](licenses/github.com/refraction-networking/utls@v1.8.2/dicttls/LICENSE)（BSD-3-Clause） | 运行（5 平台）+ core 测试 |
| github.com/ulikunitz/xz | v0.5.18 | BSD-3-Clause | [LICENSE](licenses/github.com/ulikunitz/xz@v0.5.18/LICENSE) | 运行（5 平台）+ core 测试 |
| golang.org/x/crypto | v0.54.0 | BSD-3-Clause | [LICENSE](licenses/golang.org/x/crypto@v0.54.0/LICENSE)、[PATENTS](licenses/golang.org/x/crypto@v0.54.0/PATENTS) | 运行（5 平台）+ core 测试 |
| golang.org/x/exp | v0.0.0-20240506185415-9bf2ced13842 | BSD-3-Clause | [LICENSE](licenses/golang.org/x/exp@v0.0.0-20240506185415-9bf2ced13842/LICENSE)、[PATENTS](licenses/golang.org/x/exp@v0.0.0-20240506185415-9bf2ced13842/PATENTS) | 运行（5 平台）+ core 测试 |
| golang.org/x/net | v0.57.0 | BSD-3-Clause | [LICENSE](licenses/golang.org/x/net@v0.57.0/LICENSE)、[PATENTS](licenses/golang.org/x/net@v0.57.0/PATENTS) | 运行（5 平台）+ core 测试 |
| golang.org/x/sys | v0.47.0 | BSD-3-Clause | [LICENSE](licenses/golang.org/x/sys@v0.47.0/LICENSE)、[PATENTS](licenses/golang.org/x/sys@v0.47.0/PATENTS) | 运行（5 平台）+ core 测试 |
| golang.org/x/text | v0.40.0 | BSD-3-Clause | [LICENSE](licenses/golang.org/x/text@v0.40.0/LICENSE)、[PATENTS](licenses/golang.org/x/text@v0.40.0/PATENTS) | 运行（5 平台）+ core 测试 |
| github.com/stretchr/objx | v0.5.3 | MIT | [LICENSE](licenses/github.com/stretchr/objx@v0.5.3/LICENSE) | 仅 core 测试 |
| github.com/stretchr/testify | v1.12.1 | MIT | [LICENSE](licenses/github.com/stretchr/testify@v1.12.1/LICENSE)、[internal/difflib/LICENSE](licenses/github.com/stretchr/testify@v1.12.1/internal/difflib/LICENSE)（BSD-3-Clause）、[internal/spew/LICENSE](licenses/github.com/stretchr/testify@v1.12.1/internal/spew/LICENSE)（ISC） | 仅 core 测试 |
| go.uber.org/goleak | v1.3.0 | MIT | [LICENSE](licenses/go.uber.org/goleak@v1.3.0/LICENSE) | 仅 core 测试 |
| go.yaml.in/yaml/v3 | v3.0.5 | MIT + Apache-2.0 | [LICENSE](licenses/go.yaml.in/yaml/v3@v3.0.5/LICENSE)、[NOTICE](licenses/go.yaml.in/yaml/v3@v3.0.5/NOTICE) | 仅 core 测试 |
| 模块 | 基线（832a525）状态 | 当前状态 |
| go.uber.org/goleak | 仅测试 | 仅 core 测试 |
| golang.org/x/time | 仅测试 | **当前未链接**（core 已移除该依赖）；[历史许可](licenses/golang.org/x/time@v0.15.0/LICENSE)、[PATENTS](licenses/golang.org/x/time@v0.15.0/PATENTS) 保留，未删除 |
