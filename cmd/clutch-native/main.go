// Command clutch-native is clutch.rex's native helper. See
// docs/native-helper.md in clutch.rex for the protocol.
package main

import (
	"os"

	"github.com/kevinswiber/native.rex/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:]))
}
