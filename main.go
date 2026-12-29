package main

import (
	"log/slog"
	"os"
)

// Do not start a managed connector while the stock platform cannot safely provide
// tenant-scoped OAuth credentials. Its transport and callback tests remain runnable.
func main() {
	slog.Error("Netatmo connector is a blocked source candidate: secure tenant credential broker unavailable")
	os.Exit(1)
}
