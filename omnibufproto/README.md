# omnibufproto

[![CI](https://github.com/omnibuf/omnibuf-go/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/omnibuf/omnibuf-go/actions/workflows/ci.yml?query=branch%3Amain)
[![License: Apache-2.0](https://img.shields.io/badge/License-Apache--2.0-blue.svg)](https://github.com/omnibuf/omnibuf-go/blob/main/LICENSE)
[![Website](https://img.shields.io/badge/website-omnibuf.com-111111?style=flat&labelColor=111111&color=D4FF33)](https://omnibuf.com/go)

OmniBuf binary codec for standard `google.golang.org/protobuf` (`proto.Message`) types.

## Install

```bash
go get github.com/omnibuf/omnibuf-go/omnibufproto
```

## Usage

```go
package main

import (
	"fmt"

	"github.com/omnibuf/omnibuf-go/omnibufproto"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func main() {
	in := wrapperspb.String("hello omnibuf")

	wire, err := omnibufproto.Marshal(in)
	if err != nil {
		panic(err)
	}

	var out wrapperspb.StringValue
	if err := omnibufproto.Unmarshal(wire, &out); err != nil {
		panic(err)
	}

	fmt.Println(out.GetValue())
}
```

Use `omnibufproto.MarshalOptions{SelfDescribing: true}` to emit Field #0 schema metadata inline, or `omnibufproto.MarshalDeterministic` for deterministic map key ordering.

## License

Apache-2.0. See [LICENSE](https://github.com/omnibuf/omnibuf-go/blob/main/LICENSE).
