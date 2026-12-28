package main

import (
	"fmt"
	"io"

	"github.com/felipecaninnovaes/legarr/internal/auth"
)

// resetAuth runs `legarr reset-auth` and returns the exit code. It works the
// same whether legarr is running or not.
func resetAuth(configDir string, stdout, stderr io.Writer) int {
	if err := auth.RequestReset(configDir); err != nil {
		_, _ = fmt.Fprintln(stderr, "reset-auth:", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "The account and every session in %s will be deleted the next time legarr starts.\n"+
		"If legarr is running, restart it now, then open it from the local network to create the new account.\n"+
		"The queue, the history and the API key are kept.\n", configDir)
	return 0
}
