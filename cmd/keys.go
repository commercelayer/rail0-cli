package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"charm.land/huh/v2"
	"github.com/rail0/cli/internal/ui"
	"github.com/spf13/cobra"
	"github.com/zalando/go-keyring"
)

// keyringService is the service name under which signing keys are stored in the
// OS keychain; each key is one entry keyed by its name.
const keyringService = "rail0-cli"

// keysCmd groups the generate/add/rm/address verbs. It deliberately does NOT list the
// saved keys: an OS keychain cannot be enumerated, so any listing could only
// replay the name index in the config file — a copy, which drifts. Delete the
// config, or copy one between machines, and that listing confidently reports
// keys the keychain does not have, or omits ones it does. A list that can be
// wrong is worse than no list, because nothing about its output says which
// kind of answer you are looking at.
//
// So the only way to ask about a key is to name it: `keys address <name>` hits
// the keychain directly and either derives the address or says the key is not
// there. It cannot be stale, because there is no copy in the path. (#139)
var keysCmd = &cobra.Command{
	Use:   "keys",
	Short: "Generate signing keys locally and manage them in the OS keychain",
	Long: `Create a new wallet key pair locally with 'rail0 keys generate' (offline; the
private key is printed once and stored nowhere).

Save signing keys in the OS keychain and reference them as "@name" on the
--private-key flag (e.g. 'rail0 payments create -p @payer'), instead of pasting
a raw key or exporting RAIL0_PRIVATE_KEY.

The secret never touches the config file or your shell history. Backends: macOS
Keychain, Windows Credential Manager, Linux Secret Service. On a system without
one (e.g. headless Linux) add/rm/address return an error; use --private-key /
RAIL0_PRIVATE_KEY there.

There is no listing of saved keys, by design: a keychain cannot be enumerated,
so a list could only report a copy of the names kept alongside the config — and
that copy drifts. Ask about one key at a time with 'rail0 keys address <name>',
which reads the keychain itself and cannot go stale.

'rail0 balance <name|address>' reads an address's on-chain balance straight from
the chain, and takes a saved key's name.`,
	Example: `  rail0 keys generate
  rail0 keys add payer
  rail0 payments create -p @payer …
  rail0 keys address payer
  rail0 balance payer
  rail0 keys rm payer`,
}

var keysAddCmd = &cobra.Command{
	Use:   "add <name>",
	Short: "Save a signing key in the OS keychain (prompts for the key; names must be unique)",
	Long: `Save a signing key in the OS keychain under a name, then use it as @name on
--private-key anywhere a key is taken.

The secret is PROMPTED (hidden), never taken as an argument, so it stays out of
your shell history and out of the process list. It goes to the keychain; only
the NAME is written to the config file, so the config can be copied between
machines without carrying a secret.

Because names live in the config and secrets live in the keychain, the two can
disagree — delete the config, or move it between machines, and the keychain may
still hold an entry the name index no longer lists. This command REFUSES to
write over such an orphan rather than asking yes/no: a private key cannot be
recovered, and a confirmation in that position is one people answer by reflex.
'keys rm <name>' clears it, and is the only way to, since a keychain cannot be
enumerated — which is exactly why the name index exists.`,
	Example: `  rail0 keys add payer`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		// Agent mode: the key would be read from stdin, which there is neither a person
		// nor, usually, a pipe that ends. Refused before anything is asked or looked up.
		if err := refuseInAgentMode(cmd, "it reads a private key from the terminal or a pipe — "+
			"save the key in a terminal and give the agent only its @name"); err != nil {
			return err
		}
		name := args[0]
		if strings.HasPrefix(name, "@") {
			return usagef("key name must not include the leading '@'")
		}
		cfg, err := loadConfigForWrite()
		if err != nil {
			return err
		}
		if slices.Contains(cfg.Keys, name) {
			return fmt.Errorf("key %q already exists; remove it first with 'rail0 keys rm %s'", name, name)
		}
		// The index is not the only place a key can live. Ask the KEYCHAIN too,
		// because the two can disagree: delete config.yaml to "start clean", or copy
		// a config between machines, and the index no longer lists an entry the
		// keychain still holds. The write below is an unconditional Set, so without
		// this probe `keys add payer` would overwrite that orphaned secret with no
		// warning and no way back — and if it held funds, they are gone. A key is the
		// one thing in this tool that cannot be re-derived, so it refuses rather than
		// prompting: an interactive "overwrite? [y/N]" is exactly the prompt someone
		// answers by reflex. (#70)
		//
		// Only "no such entry" clears the way. Any other failure (a locked keychain, an
		// unlock dialog cancelled) says nothing about what is there, and the write can
		// succeed a moment later, once unlocked, over the key that could not be seen.
		orphaned, err := keyring.Get(keyringService, name)
		if err != nil && !errors.Is(err, keyring.ErrNotFound) {
			return fmt.Errorf("could not check the OS keychain for an existing key named %q, so nothing was saved "+
				"(unlock the keychain and run the command again): %w", name, err)
		}
		if orphaned != "" {
			return fmt.Errorf(
				"the OS keychain already holds a key named %q, even though it is not in the local index "+
					"(a deleted or copied config.yaml does this).\n"+
					"Refusing to overwrite it — a private key cannot be recovered.\n"+
					"Inspect it with 'rail0 keys address %s', then either choose another name or "+
					"delete it deliberately with 'rail0 keys rm %s --yes'",
				name, name, name,
			)
		}

		// Read the secret without it ever being a CLI argument (no shell history).
		hexKey, err := promptSecret("Private key (0x-prefixed hex, hidden)")
		if err != nil {
			return err
		}
		hexKey = strings.TrimSpace(hexKey)
		addr, err := addressFromKey(hexKey) // validates the secp256k1 key
		if err != nil {
			return err
		}
		if err := keyring.Set(keyringService, name, hexKey); err != nil {
			return fmt.Errorf("could not save the key to the OS keychain: %w", err)
		}
		cfg.Keys = append(cfg.Keys, name)
		if err := cfg.Save(); err != nil {
			_ = keyring.Delete(keyringService, name) // roll back the secret on index failure
			return err
		}
		// Echo the derived address (never the secret) as confirmation.
		return ui.RunAPI(func() (any, error) {
			return map[string]any{"status": "saved", "key": name, "address": addr}, nil
		})
	},
}

var keysRemoveCmd = &cobra.Command{
	Use:     "rm <name>",
	Short:   "Remove a saved signing key from the OS keychain",
	Example: `  rail0 keys rm payer`,
	Args:    cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		name := args[0]
		cfg, err := loadConfigForWrite()
		if err != nil {
			return err
		}
		// Removal must reach an ORPHANED entry — one the keychain holds but the index
		// does not list — or `keys add` refusing to overwrite it (#70) would leave the
		// name permanently unusable: not addable, and not removable either. So when the
		// index has no such key, fall back to asking the keychain directly. `keys` can't
		// list these (the keychain backend cannot be enumerated, which is why the index
		// exists), so this is the only way to clear one.
		indexed := slices.Contains(cfg.Keys, name)
		if !indexed {
			_, kerr := keyring.Get(keyringService, name)
			if errors.Is(kerr, keyring.ErrNotFound) {
				return fmt.Errorf("unknown key %q", name)
			}
			if kerr != nil {
				return fmt.Errorf("could not read the OS keychain: %w", kerr)
			}
		}

		scope := "from the OS keychain"
		if !indexed {
			scope = "from the OS keychain (an orphaned entry, not in the local index)"
		}
		if err := confirmDestructive(fmt.Sprintf("Remove signing key %q %s? This cannot be undone.", name, scope)); err != nil {
			return err
		}
		if err := keyring.Delete(keyringService, name); err != nil && !errors.Is(err, keyring.ErrNotFound) {
			return fmt.Errorf("could not remove the key from the OS keychain: %w", err)
		}
		cfg.Keys = slices.DeleteFunc(cfg.Keys, func(k string) bool { return k == name })
		if err := cfg.Save(); err != nil {
			return err
		}
		return ui.RunAPI(func() (any, error) {
			return map[string]any{"status": "removed", "key": name}, nil
		})
	},
}

var keysAddressCmd = &cobra.Command{
	Use:     "address <name>",
	Short:   "Show the EVM address derived from a saved key (the address, never the key)",
	Example: `  rail0 keys address payer`,
	Args:    cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		hexKey, err := loadKey(args[0])
		if err != nil {
			return err
		}
		addr, err := addressFromKey(hexKey)
		if err != nil {
			return err
		}
		return ui.RunAPI(func() (any, error) {
			return map[string]any{"key": args[0], "address": addr}, nil
		})
	},
}

// loadKey fetches a saved key's secret from the OS keychain by name. Shared by
// `keys address` and signing-key resolution ("@name" on --private-key).
func loadKey(name string) (string, error) {
	secret, err := keyring.Get(keyringService, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", fmt.Errorf("unknown key %q — add it with 'rail0 keys add %s'", name, name)
	}
	if err != nil {
		return "", fmt.Errorf("could not read the key from the OS keychain: %w", err)
	}
	return secret, nil
}

// promptSecret reads a secret without echoing it. On a TTY it shows a masked
// huh input; when stdin is piped it reads a single line, so scripts can feed the
// key in without it appearing in the shell history or process arguments.
func promptSecret(label string) (string, error) {
	if !interactive() {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			// Nothing was piped: the caller gave no key at all. "read key from stdin:
			// EOF" said what the CLI tried, not what was missing.
			return "", missingKeyError()
		}
		return line, nil
	}
	var v string
	err := huh.NewInput().Title(label).EchoMode(huh.EchoModePassword).Value(&v).Run()
	if errors.Is(err, huh.ErrUserAborted) {
		// ErrAborted, not a fresh error: cancelling the key prompt is the same
		// "user said no" as any other cancellation, and must exit 130. (#65)
		return "", ErrAborted
	}
	return v, err
}

func init() {
	addYesFlag(keysRemoveCmd)
	keysRemoveCmd.ValidArgsFunction = completeKeyNames
	keysAddressCmd.ValidArgsFunction = completeKeyNames
	keysCmd.AddCommand(keysGenerateCmd, keysAddCmd, keysRemoveCmd, keysAddressCmd)
}
