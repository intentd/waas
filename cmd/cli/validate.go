package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/intentd/waas/cmd/cli/cmdutil"
	"github.com/intentd/waas/internal/services"
)

func validateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "validate [services file]",
		Short: "check waas.yaml and --set, and the services file",
		Long: `Checks the repository's waas.yaml and the settings --set gives, and the
services file: the one given, YAML or JSON, the extension optional; else the
one waas.yaml names, else services.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			l, err := cmdutil.Layers(cmd)
			if err != nil {
				return err
			}
			c := l.Local
			out := cmd.OutOrStdout()
			if c != nil {
				fmt.Fprintln(out, "✅ waas.yaml")
			}
			var file string
			if len(args) > 0 {
				file = args[0]
			}
			if file == "" {
				file = c.ServicesFile()
			}
			if file == "" {
				file = "services"
			}
			f, err := services.Load(file)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(out, "✅ %s: %s, %s\n", f.Path, cmdutil.Count(len(f.Services), "service"), cmdutil.Count(len(f.Environments), "environment"))
			return err
		},
	}
	return cmd
}
