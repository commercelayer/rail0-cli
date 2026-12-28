package cmd

import (
	"strings"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/rail0/cli/internal/ui"
)

// Links to a chain's block explorer, built from the explorer_url the gateway gives for
// each chain. Only what a terminal shows uses them: the result of a command is still the
// gateway's own.

// chainByID is a chain of the cached catalogue (one GET /blockchains per process), nil
// when the catalogue does not list it or cannot be read.
func chainByID(id int) *rail0.Blockchain {
	if id == 0 {
		return nil
	}
	chains := chainCatalog()
	for i := range chains {
		if chains[i].ChainID == id {
			return &chains[i]
		}
	}
	return nil
}

// explorerTxURL is a transaction's page on its chain's explorer, "" when there is no hash
// yet or the chain has no explorer.
func explorerTxURL(chain *rail0.Blockchain, hash string) string {
	if chain == nil || !txHashPattern.MatchString(hash) {
		return ""
	}
	base := strings.TrimRight(chain.ExplorerURL, "/")
	if !strings.HasPrefix(base, "https://") && !strings.HasPrefix(base, "http://") {
		return ""
	}
	return base + "/tx/" + hash
}

// txHash is a transaction's hash, "" while it has none.
func txHash(tx *rail0.Transaction) string {
	if tx == nil || tx.TransactionHash == nil {
		return ""
	}
	return string(*tx.TransactionHash)
}

// explorerColumn is the last column of a payment's transaction tables: the page of each
// row's transaction. Last because it is the widest, so it is the first to go on a narrow
// terminal; it has no Max because a cut link opens nothing.
func explorerColumn(chainID int, hashField string) ui.Column {
	return ui.Column{Header: "explorer", Dropped: "explorer links need a wider terminal — 'rail0 open <rail0Id> --tx' opens the last one", Value: func(row map[string]any) string {
		return explorerTxURL(chainByID(chainID), str(row, hashField))
	}}
}
