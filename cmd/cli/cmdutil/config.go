package cmdutil

import (
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/intentd/waas/internal/config"
)

// SettingsFlags are -f and --set, where every command's settings come from.
func SettingsFlags(fs *pflag.FlagSet) {
	fs.StringP("file", "f", "", "waas's settings, waas.yaml, or a directory holding one (default: the working directory's, when there is one)")
	fs.StringArray("set", nil, "a setting over waas.yaml's, path=value: the field's dotted path, and a YAML value, such as deliver.signing.key=gcpkms://… or gitlab.include=[a, b]; repeat for more, the last winning")
}

// Layers are the settings cmd starts with: --set, and the repository's
// waas.yaml (-f, else the working directory's).
func Layers(cmd *cobra.Command) (config.Layers, error) {
	file, _ := cmd.Flags().GetString("file")
	sets, _ := cmd.Flags().GetStringArray("set")
	return config.Read(file, sets)
}
