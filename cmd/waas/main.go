// Command waas does the data work of waas's workflows (see package cli).
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/intentd/waas/cmd/cli"
	"github.com/intentd/waas/internal/ci"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := cli.Command().ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "❌", err)
		// In a CI with a summary, the failure is there too; plain has
		// printed it already.
		_ = ci.Detect(os.Getenv, nil).Summary("## waas failed\n\n```\n" + err.Error() + "\n```")
		os.Exit(1)
	}
}
