package main

import (
	_ "embed"
	"fmt"
	"os"

	"github.com/tomatemozzarella/spoolman-connect/internal/extension"
)

//go:embed openapi.json
var openAPI []byte

func main() {
	if err := extension.Run(openAPI); err != nil {
		fmt.Fprintln(os.Stderr, extension.Name+":", err)
		os.Exit(1)
	}
}
