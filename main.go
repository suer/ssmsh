package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/suer/ssmsh/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		if !errors.Is(err, cmd.ErrNoArgs) {
			fmt.Fprintln(os.Stderr, "Error:", err)
		}
		os.Exit(1)
	}
}
