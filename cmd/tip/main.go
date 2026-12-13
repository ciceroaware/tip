// SPDX-License-Identifier: MIT

// Command tip is a lightweight CLI for managing Windows TSF TIP DLLs.
package main

import (
	"fmt"
	"os"

	"github.com/ciceroaware/tip/internal/cli"
	"github.com/ciceroaware/tip/internal/win32"
)

func main() {
	cleanArgs, outWriter, errWriter, cleanup, err := win32.StripAndAttachElevatedPipes(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %s\n", err)
		os.Exit(cli.ExitError)
	}

	code := cli.Execute(cleanArgs, os.Stdin, outWriter, errWriter)
	cleanup()
	os.Exit(code)
}
