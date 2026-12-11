module github.com/omnibuf/omnibuf-go/omnibufconnect

go 1.26.0

replace (
	github.com/omnibuf/omnibuf-go => ..
	github.com/omnibuf/omnibuf-go/omnibufproto => ../omnibufproto
)

require (
	connectrpc.com/connect/v2 v2.2.0
	github.com/omnibuf/omnibuf-go v0.2.14
	github.com/omnibuf/omnibuf-go/omnibufproto v0.2.14
)

require (
	github.com/coder/websocket v1.8.15 // indirect
	google.golang.org/protobuf v1.37.0-rc.1 // indirect
)
