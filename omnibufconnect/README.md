# omnibufconnect

[![CI](https://github.com/omnibuf/omnibuf-go/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/omnibuf/omnibuf-go/actions/workflows/ci.yml?query=branch%3Amain)
[![License: Apache-2.0](https://img.shields.io/badge/License-Apache--2.0-blue.svg)](https://github.com/omnibuf/omnibuf-go/blob/main/LICENSE)
[![Website](https://img.shields.io/badge/website-omnibuf.com-111111?style=flat&labelColor=111111&color=D4FF33)](https://omnibuf.com/go)

OmniBuf `connect.Codec` and `connect.StableCodec` for `connectrpc.com/connect/v2`.

## Install

```bash
go get github.com/omnibuf/omnibuf-go/omnibufconnect
```

## Usage

```go
package main

import (
	"net/http"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/omnibuf/omnibuf-go/omnibufconnect"
)

func setup(server *connect.Server) *connect.Client {
	// Server: accept both "omnibuf" and "x-omnibuf".
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server, omnibufconnect.ServerOptions()...)

	// Client: send compact "omnibuf" (or use SelfDescribingClientOptions() for "x-omnibuf").
	transport := connecthttp.NewTransport(
		http.DefaultClient,
		"https://api.example.com",
		omnibufconnect.ClientOptions()...,
	)
	return connect.NewClient(transport)
}
```

## License

Apache-2.0. See [LICENSE](https://github.com/omnibuf/omnibuf-go/blob/main/LICENSE).
