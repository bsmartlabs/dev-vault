package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bsmartlabs/dev-vault/internal/config"
	"github.com/bsmartlabs/dev-vault/internal/pathpolicy"
	"github.com/bsmartlabs/dev-vault/internal/secretprovider"
)

type Dependencies struct {
	Version string
	Commit  string
	Date    string

	OpenSecretAPI func(cfg config.Config, profileOverride string) (secretprovider.SecretAPI, error)

	Now                func() time.Time
	Hostname           func() (string, error)
	ResolveProjectPath func(rootDir string, rel string) (string, error)
}

func DefaultDependencies(version, commit, date string, openSecretAPI func(cfg config.Config, profileOverride string) (secretprovider.SecretAPI, error)) Dependencies {
	return Dependencies{
		Version:            version,
		Commit:             commit,
		Date:               date,
		OpenSecretAPI:      openSecretAPI,
		Now:                time.Now,
		Hostname:           os.Hostname,
		ResolveProjectPath: pathpolicy.ResolveProjectFile,
	}
}

// normalizeDashHelp converts the Go-flag-style "-help" to pflag-style "--help"
// so that Cobra recognises it. Without this, pflag interprets "-help" as the
// concatenation of short flags -h -e -l -p and errors on the unknown letters.
func normalizeDashHelp(root *cobra.Command, args []string) []string {
	if !slices.Contains(args, "-help") {
		return args
	}
	target, _, _ := root.Find(args)
	out := slices.Clone(args)
	for i := 0; i < len(out); i++ {
		a := out[i]
		if a == "--" {
			break
		}
		if a == "-help" {
			out[i] = "--help"
		} else if name, ok := strings.CutPrefix(a, "--"); ok {
			// A separate option value is literal even if it looks like a flag.
			if flag := target.Flag(name); flag != nil && flag.NoOptDefVal == "" {
				i++
			}
		}
	}
	return out
}

func Run(args []string, stdout, stderr io.Writer, deps Dependencies) int {
	if len(args) == 0 {
		args = []string{"dev-vault"}
	}

	var configPath, profileOverride string

	// Cobra's HelpFunc cannot return errors to Execute.
	var helpErr error

	rootCmd := &cobra.Command{
		Use:   "dev-vault",
		Short: "Pull/push Scaleway Secret Manager secrets to disk for local development.",
		Long: `dev-vault
  Pull/push Scaleway Secret Manager secrets to disk for local development.

Hard safety constraints:
  - Refuses to operate on secret names that do not end with '-dev'.
  - Never prints secret payloads.
  - Pull writes files atomically and chmods them to 0600 (on Unix).

Batch behavior:
  - mapping.mode is required and must be pull, push, or skip.
  - pull --all includes only mapping entries with mapping.mode=pull.
  - push --all includes only mapping entries with mapping.mode=push.
  - mapping.mode=skip is excluded from both pull --all and push --all.
  - Explicit pull/push names must satisfy mapping.mode for that command.

Notes for automation/LLMs:
  - Global options can be passed either before the command or as command options (e.g. 'pull --config ...').
  - Exit codes: 0=success, 1=runtime error, 2=usage error.`,
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetOut(stderr)
			_ = cmd.Usage()
			return usageError(fmt.Errorf("expected a subcommand"))
		},
	}
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(stderr)
	rootCmd.CompletionOptions.HiddenDefaultCmd = true
	helpCmd := newHelpCmd(rootCmd, stdout)
	rootCmd.SetHelpCommand(helpCmd)

	// Override Cobra's built-in HelpFunc so write errors are not swallowed.
	rootCmd.SetHelpFunc(func(cmd *cobra.Command, _ []string) {
		if cmd == helpCmd {
			helpErr = cmd.RunE(cmd, cmd.Flags().Args())
		} else {
			helpErr = outputError(writeHelp(cmd, stdout))
		}
	})

	rootCmd.PersistentFlags().StringVar(&configPath, "config", "",
		fmt.Sprintf("Path to %s (default: search upward from cwd)", config.DefaultConfigName))
	rootCmd.PersistentFlags().StringVar(&profileOverride, "profile", "",
		"Scaleway config profile override (uses ~/.config/scw/config.yaml)")

	rootCmd.AddCommand(
		newVersionCmd(deps, stdout),
		newListCmd(deps, stdout, stderr, &configPath, &profileOverride),
		newPullCmd(deps, stdout, stderr, &configPath, &profileOverride),
		newPushCmd(deps, stdout, stderr, &configPath, &profileOverride),
	)

	rootCmd.SetArgs(normalizeDashHelp(rootCmd, args[1:]))
	err := rootCmd.Execute()
	if err == nil {
		err = helpErr
	}
	if err != nil {
		var cmdErr *commandError
		if errors.As(err, &cmdErr) {
			if cmdErr.kind != commandErrorHelp {
				if _, writeErr := fmt.Fprintln(stderr, err.Error()); writeErr != nil {
					return 1
				}
			}
			return exitCodeForError(err)
		}
		if _, writeErr := fmt.Fprintln(stderr, err.Error()); writeErr != nil {
			return 1
		}
		return 2
	}

	return 0
}

func newHelpCmd(rootCmd *cobra.Command, stdout io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "help [command]",
		Short: "Help about any command",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return usageError(fmt.Errorf("help accepts at most one command name, got %d arguments", len(args)))
			}
			target := rootCmd
			if len(args) == 1 {
				found, _, err := rootCmd.Find(args)
				if err != nil || found == rootCmd || found.Name() == "help" {
					return usageError(fmt.Errorf("unknown command for help: %s", args[0]))
				}
				target = found
			}
			return outputError(writeHelp(target, stdout))
		},
	}
}

func writeHelp(cmd *cobra.Command, w io.Writer) error {
	cmd.InitDefaultHelpFlag()
	_, err := fmt.Fprintf(w, "%s\n\n%s", cmp.Or(cmd.Long, cmd.Short), cmd.UsageString())
	return err
}

func runtimeDepsMissing(deps Dependencies) bool {
	return deps.OpenSecretAPI == nil || deps.Now == nil || deps.Hostname == nil || deps.ResolveProjectPath == nil
}
