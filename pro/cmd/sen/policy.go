package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/nosaka4i/sentient/pro/internal/collector/tetragon/policy"
)

// noiseEnv is the machine the noise locations are detected on; tests replace
// it so they do not run the real go command.
var noiseEnv = policy.SystemEnv

func newPolicyCmd() *cobra.Command {
	var homes []string
	var check bool
	var policyFile, verbosity string
	cmd := &cobra.Command{
		Use:   "policy",
		Short: "Print the Tetragon policy sentient needs (does not install it)",
		Long: `Print the Tetragon TracingPolicy that makes Tetragon report what sentient records.
It only prints; nothing is installed or changed. Install it yourself, once:

  sen policy | sudo tee /etc/tetragon/tetragon.tp.d/sentient.yaml
  sudo systemctl restart tetragon

The policy names no agent. Tetragon reports the events for every process and
sentientd keeps the agent's tree and drops the rest, so nothing needs to be
regenerated when an agent, Claude or another, updates. File opens are reported
under your home directory, /tmp and the system files an agent should not read
(--home adds other users' homes).

--verbosity says how much the kernel reports (see docs/capture-verbosity.md): essential,
the default, leaves out the opens of build caches and toolchains; extended and
complete ask for everything. Run sentientd at the same level.

Tetragon's own JSON export may be on or off; sentient does not read it. When on, it
keeps recent events of every process (root-only, rotated) in /var/log/tetragon.

sen policy --check compares what is installed with what sentient needs: the policy is
installed and covers your home, Tetragon loaded it, and whether the JSON export is on.
It needs no privileges and exits 1 when anything is wrong.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(homes) == 0 {
				h, err := os.UserHomeDir()
				if err != nil {
					return fmt.Errorf("no home directory (use --home): %w", err)
				}
				homes = []string{h}
			}
			if check {
				rep := policy.Check(policy.CheckOptions{PolicyFile: policyFile, Homes: homes})
				w := cmd.OutOrStdout()
				for _, l := range rep.Lines {
					mark := " "
					if !l.OK {
						mark = "!"
					}
					fmt.Fprintf(w, "%s %-9s %s\n", mark, l.Label+":", l.Text)
				}
				if !rep.OK() {
					cmd.SilenceUsage = true
					return fmt.Errorf("policy check failed")
				}
				return nil
			}
			level, err := policy.ParseVerbosity(verbosity)
			if err != nil {
				return err
			}
			p, err := policy.RenderWith(policy.Options{Homes: homes, Verbosity: level, Noise: policy.DetectNoise(homes, noiseEnv())})
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), p)
			return err
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "check the installed policy and Tetragon's settings; exit 1 if anything is wrong")
	cmd.Flags().StringVar(&policyFile, "policy-file", policy.DefaultPolicyFile, "the installed policy --check reads")
	cmd.Flags().StringVar(&verbosity, "verbosity", "essential", "how much the kernel reports: essential (leaves out build caches, toolchains and system libraries), extended or complete")
	cmd.Flags().StringSliceVar(&homes, "home", nil, "home directory whose file opens the policy reports; repeatable (default your home)")
	return cmd
}
