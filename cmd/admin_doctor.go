package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/ethereum/go-ethereum/common"
	"github.com/rail0/cli/internal/chainread"
	"github.com/rail0/cli/internal/config"
	"github.com/rail0/cli/internal/token"
	"github.com/rail0/cli/internal/ui"
	"github.com/spf13/cobra"
)

// 'rail0 admin doctor': everything an operation needs, checked in one go, each problem
// with what to do about it. Only reads: it signs nothing, sends no transaction and
// changes no setting.

var (
	doctorKey     string
	doctorChainID int
)

const (
	checkOK      = "ok"
	checkWarning = "warning"
	checkError   = "error"
	checkSkipped = "skipped"
)

// doctorCheck is one line of the report. Remedy is what to do, for a warning or an error.
type doctorCheck struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message"`
	Remedy  string `json:"remedy,omitempty"`
}

// doctorReport is the whole answer; its Status is the worst check's.
type doctorReport struct {
	Status string        `json:"status"`
	Checks []doctorCheck `json:"checks"`
}

func (r *doctorReport) add(name, status, message, remedy string) {
	r.Checks = append(r.Checks, doctorCheck{Name: name, Status: status, Message: message, Remedy: remedy})
	if status == checkError || (status == checkWarning && r.Status == checkOK) {
		r.Status = status
	}
}

var adminDoctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Check everything an operation needs, with a remedy for each problem",
	Long: `Check in one go what an operation needs, and say what to do about each problem:

  configuration  the environment, the config file, the gateway's address
  gateway        it answers, and its database does
  session        signed in, not expired, and an operator's
  diagnostics    the gateway's own verdict ('admin health')
  gateway rpc    the gateway reaches the chain ('admin health --rpc')
  key            the signing key resolves: only with -p, or RAIL0_PRIVATE_KEY
  rpc            the chain's public RPC endpoints answer from this machine
  wallet         the wallet is registered and can be paid
  gas            the wallet holds the coin that pays for transactions

The last two look at the key's wallet, or at the session's when no key is given. The
chain is --chain, or the configured one.

Only reads: nothing is signed, sent or changed. For operators, like every 'rail0 admin'
command: a session that is not an operator's is refused. Without a usable session it
still runs the checks that need none, since a missing session is one of the problems it
is here to find.

Exits 1 when a check failed, after printing the report; a warning alone exits 0.`,
	Example: `  rail0 admin doctor
  rail0 admin doctor -p @merchant-key --chain arc
  rail0 admin doctor --json | jq '.checks[] | select(.status != "ok")'`,
	Args: cobra.NoArgs,
	RunE: operatorOnly(func(_ *cobra.Command, _ []string) error {
		var report *doctorReport
		run := func() (any, error) {
			var err error
			report, err = runDoctor(context.Background(), doctorKey, doctorChainID)
			return report, err
		}
		if ui.IsMachineOutput() || ui.IsQuiet() {
			if err := ui.RunAPI(run); err != nil {
				return err
			}
		} else {
			if _, err := run(); err != nil {
				return err
			}
			printDoctor(report)
		}
		if report.Status != checkError {
			return nil
		}
		var failed []string
		for _, c := range report.Checks {
			if c.Status == checkError {
				failed = append(failed, c.Name)
			}
		}
		return fmt.Errorf("these checks failed: %s", strings.Join(failed, ", "))
	}),
}

// runDoctor makes the checks. Its only error is the gateway refusing the session as not
// an operator's: then there is no report, as for every other admin command.
func runDoctor(ctx context.Context, key string, chainID int) (*doctorReport, error) {
	r := &doctorReport{Status: checkOK}
	baseURL := resolveBaseURL()

	if _, err := config.Load(); err != nil {
		r.add("configuration", checkError, err.Error(), "fix or delete the file 'rail0 config path' names")
	} else {
		r.add("configuration", checkOK, fmt.Sprintf("environment %s, gateway %s", activeEnv(), baseURL), "")
	}

	reachable := r.checkGateway(ctx)
	sessionWallet, err := r.checkOperator(ctx, baseURL, reachable)
	if err != nil {
		return nil, err
	}
	wallet := r.checkKey(key, sessionWallet)
	if !reachable {
		// The chain list, the endpoints and the wallet all come from the gateway.
		for _, name := range []string{"rpc", "wallet", "gas"} {
			r.add(name, checkSkipped, "needs the gateway", "")
		}
		return r, nil
	}
	r.checkWalletRegistered(ctx, wallet)
	r.checkChain(ctx, chainID, wallet)
	return r, nil
}

func (r *doctorReport) checkGateway(ctx context.Context) bool {
	h, err := newReadClient().Health.Get(ctx)
	var apiErr *rail0.APIError
	switch {
	case err == nil:
		r.add("gateway", checkOK, fmt.Sprintf("%s, API %s", h.Status, h.APIVersion), "")
		return true
	case errors.As(err, &apiErr):
		msg := fmt.Sprintf("it answers HTTP %d", apiErr.Status)
		if h != nil && h.DB != "" {
			msg += ", database " + h.DB
		}
		r.add("gateway", checkError, msg, "the gateway is up but not healthy: look at its logs and its database")
	default:
		r.add("gateway", checkError, "no answer: "+err.Error(),
			"check the address ('rail0 config get base-url') and the network")
	}
	return false
}

// checkOperator checks the stored session and, with one, what only an operator may read.
// It returns the session's wallet, "" without a usable session.
func (r *doctorReport) checkOperator(ctx context.Context, baseURL string, reachable bool) (string, error) {
	const login = "sign in with an operator's key: rail0 auth login -p @key"
	skip := func(why string) {
		r.add("diagnostics", checkSkipped, why, "")
		r.add("gateway rpc", checkSkipped, why, "")
	}
	jwt := token.Load(baseURL)
	if jwt == "" {
		r.add("session", checkError, "not signed in on this gateway", login)
		skip("needs a session")
		return "", nil
	}
	claims, err := parseJWTClaims(jwt)
	if err != nil {
		r.add("session", checkError, "the stored session has expired or cannot be read", login)
		skip("needs a session")
		return "", nil
	}
	wallet, _ := claims["sub"].(string)
	_, left := tokenExpiry(claims)
	signedIn := fmt.Sprintf("signed in as %s, %s left", wallet, left)
	if !reachable {
		r.add("session", checkWarning, signedIn+"; not confirmed by the gateway", "run this again once the gateway answers")
		skip("needs the gateway")
		return wallet, nil
	}

	client := newReadClient()
	health, err := client.Admin.Health(ctx)
	var apiErr *rail0.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Status {
		case http.StatusForbidden:
			return "", err
		case http.StatusUnauthorized:
			r.add("session", checkError, "the gateway no longer accepts the stored session", login)
			skip("needs a session")
			return wallet, nil
		}
	}
	r.add("session", checkOK, signedIn, "")
	switch {
	case err != nil:
		r.add("diagnostics", checkError, "cannot be read: "+err.Error(), "try 'rail0 admin health'")
	case health.Status == "ok":
		r.add("diagnostics", checkOK, "every check is ok", "")
	default:
		status := checkWarning
		if health.Status == "error" {
			status = checkError
		}
		r.add("diagnostics", status, fmt.Sprintf("%s: %s", health.Status, strings.Join(failingChecks(health.Checks), ", ")),
			"'rail0 admin health' says what each one means")
	}

	rpcHealth, err := client.Admin.RPCHealth(ctx)
	switch {
	case err != nil:
		r.add("gateway rpc", checkError, "cannot be read: "+err.Error(), "try 'rail0 admin health --rpc'")
	case rpcHealth.Status == "ok":
		r.add("gateway rpc", checkOK, "the gateway reaches every chain", "")
	default:
		status := checkWarning
		if rpcHealth.Status == "error" {
			status = checkError
		}
		var bad []string
		for _, c := range rpcHealth.Chains {
			if c.Status != "ok" {
				bad = append(bad, fmt.Sprintf("%s (%s)", firstNonEmptyStr(c.Name, intOrEmpty(c.ChainID)), c.Status))
			}
		}
		r.add("gateway rpc", status, "from the gateway: "+strings.Join(bad, ", "),
			"'rail0 admin health --rpc' shows each endpoint; replace the ones that fail in the gateway's settings")
	}
	return wallet, nil
}

// checkKey resolves the signing key, when one is given, and returns the wallet the next
// checks look at: the key's, else the session's.
func (r *doctorReport) checkKey(key, sessionWallet string) string {
	secret, err := resolveSigningKey(key)
	if err != nil && key == "" {
		r.add("key", checkSkipped, "none given: pass -p @key to check one", "")
		return sessionWallet
	}
	const remedy = "check the name, or save the key again with 'rail0 keys add <name>'"
	if err != nil {
		r.add("key", checkError, err.Error(), remedy)
		return sessionWallet
	}
	address, err := addressFromKey(secret)
	if err != nil {
		// The library's error is left out: it is about the secret.
		r.add("key", checkError, "it is not a valid private key", remedy)
		return sessionWallet
	}
	r.add("key", checkOK, "signs as "+address, "")
	return address
}

func (r *doctorReport) checkWalletRegistered(ctx context.Context, wallet string) {
	if wallet == "" {
		r.add("wallet", checkSkipped, "no wallet to look at: sign in or pass -p", "")
		return
	}
	const remedy = "needed only to be paid: register it with 'rail0 wallets create', or see 'rail0 admin accounts --search <address>'"
	found, err := newReadClient().PaymentMethods.List(ctx, rail0.PaymentMethodsQuery{Address: wallet})
	var apiErr *rail0.APIError
	switch {
	case errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound, err == nil && len(found) == 0:
		r.add("wallet", checkWarning, wallet+" is not registered on this gateway, or is switched off", remedy)
	case err != nil:
		r.add("wallet", checkError, "cannot be read: "+err.Error(), "try 'rail0 payment-methods --address "+wallet+"'")
	case len(found[0].Tokens) == 0:
		r.add("wallet", checkWarning, wallet+" is registered but accepts no token",
			"add one with 'rail0 wallets tokens add'")
	default:
		r.add("wallet", checkOK, fmt.Sprintf("%s is registered, tokens accepted: %d", wallet, len(found[0].Tokens)), "")
	}
}

// checkChain probes the chain's public endpoints from this machine, each on its own, and
// reads the wallet's gas balance.
func (r *doctorReport) checkChain(ctx context.Context, chainID int, wallet string) {
	chain, err := doctorChain(ctx, chainID)
	if err != nil {
		r.add("rpc", checkError, err.Error(), "'rail0 chains' lists the chains; choose one with --chain")
		r.add("gas", checkSkipped, "needs the chain", "")
		return
	}
	name := formatChainLabel(chain.Name, chain.ChainID)
	if len(chain.PublicRPCURLs) == 0 {
		r.add("rpc", checkWarning, "the gateway publishes no public endpoint for "+name,
			"set the chain's public RPC URLs on the gateway")
		r.add("gas", checkSkipped, "needs a public endpoint", "")
		return
	}
	var working, bad []string
	for i, problem := range probeEndpoints(ctx, chain) {
		if problem == "" {
			working = append(working, chain.PublicRPCURLs[i])
		} else {
			bad = append(bad, problem)
		}
	}
	const remedy = "replace the endpoints that fail in the chain's public RPC URLs, on the gateway"
	switch {
	case len(working) == 0:
		r.add("rpc", checkError, fmt.Sprintf("%s: no public endpoint works from here: %s", name, strings.Join(bad, "; ")),
			"check this machine's network; "+remedy)
		r.add("gas", checkSkipped, "needs a public endpoint", "")
		return
	case len(bad) > 0:
		r.add("rpc", checkWarning, fmt.Sprintf("%s: %d of %d public endpoints work from here; not %s",
			name, len(working), len(chain.PublicRPCURLs), strings.Join(bad, "; ")), remedy)
	default:
		r.add("rpc", checkOK, fmt.Sprintf("%s: public endpoints working from here: %d", name, len(working)), "")
	}
	r.checkGas(ctx, chain, working, wallet)
}

func (r *doctorReport) checkGas(ctx context.Context, chain *rail0.Blockchain, urls []string, wallet string) {
	if wallet == "" {
		r.add("gas", checkSkipped, "no wallet to look at: sign in or pass -p", "")
		return
	}
	reader, err := chainread.New(urls, chainread.DefaultTimeout)
	if err == nil {
		defer reader.Close()
		wei, readErr := reader.NativeBalance(ctx, common.HexToAddress(wallet))
		if err = readErr; err == nil {
			balance := newBalanceRow("native", nativeSymbol(chain), nativeDecimals, wei).BalanceHuman
			if wei.Sign() == 0 {
				r.add("gas", checkWarning, fmt.Sprintf("%s holds no %s: it cannot send a transaction", wallet, nativeSymbol(chain)),
					"send it some; only signing a payment as the payer needs none")
				return
			}
			r.add("gas", checkOK, fmt.Sprintf("%s holds %s", wallet, balance), "")
			return
		}
	}
	r.add("gas", checkError, "the balance cannot be read: "+err.Error(), "try 'rail0 balance "+wallet+"'")
}

// doctorChain is the chain to look at: the one asked for, or the configured one.
func doctorChain(ctx context.Context, chainID int) (*rail0.Blockchain, error) {
	if chainID == 0 {
		id, _, ok, err := configuredChainID(ctx)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errChainRequired()
		}
		chainID = id
	}
	chain, err := lookupChain(ctx, strconv.Itoa(chainID))
	if err != nil {
		return nil, err
	}
	return chain, nil
}

// probeEndpoints asks every public endpoint of a chain which chain it serves, all at
// once, and returns one entry per endpoint: "" when it answers for this chain, else what
// is wrong. Only the host is named: a URL can carry an API key.
func probeEndpoints(ctx context.Context, chain *rail0.Blockchain) []string {
	out := make([]string, len(chain.PublicRPCURLs))
	var wg sync.WaitGroup
	for i, u := range chain.PublicRPCURLs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			host := "an address that is not a URL"
			if parsed, err := url.Parse(u); err == nil && parsed.Host != "" {
				host = parsed.Host
			}
			reader, err := chainread.New([]string{u}, chainread.DefaultTimeout)
			if err != nil {
				out[i] = host + " (cannot be used)"
				return
			}
			defer reader.Close()
			id, err := reader.ChainID(ctx)
			switch {
			case err != nil:
				out[i] = host + " (no answer)"
			case !id.IsInt64() || id.Int64() != int64(chain.ChainID):
				out[i] = fmt.Sprintf("%s (serves chain %s)", host, id)
			}
		}()
	}
	wg.Wait()
	return out
}

// printDoctor is the report for a person: a line per check, the remedy under the ones
// that need it.
func printDoctor(r *doctorReport) {
	marks := map[string]string{
		checkOK:      ui.TrueStyle.Render("✓"),
		checkWarning: ui.NumberStyle.Render("!"),
		checkError:   ui.ErrStyle.Render("✗"),
		checkSkipped: ui.NullStyle.Render("-"),
	}
	fmt.Println()
	for _, c := range r.Checks {
		fmt.Printf("  %s %s  %s\n", marks[c.Status], ui.LabelStyle.Render(fmt.Sprintf("%-13s", c.Name)), c.Message)
		if c.Remedy != "" {
			fmt.Printf("    %-13s  → %s\n", "", c.Remedy)
		}
	}
	fmt.Println()
}

func init() {
	adminDoctorCmd.Flags().StringVarP(&doctorKey, "private-key", "p", "",
		"Key to check, best as @name of a saved one; it is used only to work out its address")
	addChainFlag(adminDoctorCmd, &doctorChainID, "c", "Chain to check (default: the configured one)")
}
