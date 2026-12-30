package cmdutil

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/intentd/waas/internal/config"
	"github.com/intentd/waas/internal/env"
)

// SettingsFlags are -f and --set, where every command's settings come from.
func SettingsFlags(fs *pflag.FlagSet) {
	fs.StringP("file", "f", "", "waas's settings, a waas.yaml, or a directory holding one (default: $WAAS_FILE, else none: a repository's working directory isn't read)")
	fs.StringArray("set", nil, "a setting over waas.yaml's, path=value (also $WAAS_SET, one a line): the field's dotted path, and a YAML value, such as deliver.signing.key=gcpkms://… or gitlab.include=[a, b]; repeat for more, the last winning")
}

// Layers are the settings cmd starts with: --set, and the repository's
// waas.yaml (-f, else the working directory's).
func Layers(cmd *cobra.Command) (config.Layers, error) {
	file, _ := cmd.Flags().GetString("file")
	if file == "" {
		file = env.Get(env.SettingsFile, "")
	}
	sets, _ := cmd.Flags().GetStringArray("set")
	// The environment's come first: a flag wins, the last given winning.
	var fromEnv []string
	for _, line := range strings.Split(env.Get(env.Settings, ""), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			fromEnv = append(fromEnv, line)
		}
	}
	return config.Read(file, append(fromEnv, sets...))
}
