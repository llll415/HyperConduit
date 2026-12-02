module github.com/llll415/HyperConduit/sidecar

go 1.26.0

require (
	github.com/apernet/hysteria/core/v2 v2.0.0
	github.com/apernet/quic-go v0.63.1-0.20261004180939-a10df75c260c
	github.com/flanglet/kanzi-go/v2 v2.6.0
	github.com/klauspost/compress v1.17.9
	github.com/molecule-man/go-brrr v1.3.2-0.20261101111244-7f3bd1ff320b
	github.com/pierrec/lz4/v4 v4.1.34
	github.com/ulikunitz/xz v0.5.18
	golang.org/x/net v0.57.0
	golang.org/x/sys v0.47.0
)

require (
	github.com/andybalholm/brotli v1.1.0 // indirect
	github.com/quic-go/qpack v0.6.0 // indirect
	github.com/refraction-networking/utls v1.8.2 // indirect
	golang.org/x/crypto v0.54.0 // indirect
	golang.org/x/exp v0.0.0-20240506185415-9bf2ced13842 // indirect
	golang.org/x/text v0.40.0 // indirect
)

replace github.com/apernet/hysteria/core/v2 => ./hy2-core
