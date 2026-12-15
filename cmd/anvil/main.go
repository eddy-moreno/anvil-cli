package main

import (
	"fmt"
	"os"

	"github.com/eddy-moreno/anvil-cli/internal/cli"
)

func main() {
	if err := cli.Execute(os.Args[1:], cli.Options{}); err != nil {
		fmt.Fprintln(os.Stderr, "anvil:", err)
		os.Exit(1)
	}
}
