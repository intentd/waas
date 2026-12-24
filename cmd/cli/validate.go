package cli

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/intentd/waas/cmd/cli/cmdutil"
	"github.com/intentd/waas/internal/config"
	"github.com/intentd/waas/internal/services"
)

func validateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "validate [services file]",
		Short: "check waas.yaml and --set, and the services file",
		Long: `Checks waas.yaml (-f, else the working directory's: validate is about the
files here) and the settings --set gives, and a services file: the one given,
YAML or JSON, the extension optional; else the one waas.yaml names, else the
platform's catalog, services/services; else a repository's own services.yaml,
checked as the block it is: it has to say only how services are made.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			l, err := cmdutil.Layers(cmd)
			if err != nil {
				return err
			}
			c := l.Local
			if c == nil {
				found, err := config.Find(".")
				if err != nil {
					return err
				}
				if found != "" {
					if c, err = config.Load(found); err != nil {
						return err
					}
				}
			}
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
				file = filepath.Join(config.DefaultServicesDir, config.DefaultServicesCatalog)
				if _, err := services.Find(file); services.IsNotExist(err) {
					// A repository: its own block of services.
					path, n, err := services.ValidateBlock(config.DefaultServicesLocal)
					if services.IsNotExist(err) {
						return fmt.Errorf("no services file: %s in the GitOps repository, or a repository's own %s", file, config.DefaultServicesLocal)
					} else if err != nil {
						return err
					}
					_, err = fmt.Fprintf(out, "✅ %s: a repository's block, %s\n", path, cmdutil.Count(n, "service"))
					return err
				}
			}
			f, err := services.Load(file)
			if err != nil {
				return err
			}
			title := f.Path
			if f.Name != "" {
				title += " (" + f.Name + ")"
			}
			_, err = fmt.Fprintf(out, "✅ %s: %s, %s\n", title, cmdutil.Count(len(f.Services), "service"), cmdutil.Count(len(f.Environments), "environment"))
			return err
		},
	}
	return cmd
}
