// Command lester finds and reclaims disk space on macOS, Linux, WSL2 and Windows.
package main

import (
	"os"

	"github.com/fazledyn/lester/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
