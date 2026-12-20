// Command fixturealamino is the alamino command-line program carrying the
// fixture packs of internal/pack/packtest in the place of the packs built in.
// The tests that run a card down a fixture pack give it to the helper
// commands of the card's roles, which call the program to hand off, ask and
// complete. It is never released.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/mika-rafie/alamino/internal/cli"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/pack/packtest"
)

func main() {
	lib, err := pack.Open(packtest.FS())
	if err != nil {
		fmt.Fprintln(os.Stderr, "fixturealamino:", err)
		os.Exit(1)
	}
	os.Exit(cli.Run(cli.WithPacks(context.Background(), lib), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
