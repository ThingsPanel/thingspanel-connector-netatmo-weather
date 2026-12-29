package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	sdk "github.com/thingspanel/device-connector-sdk-go"
)

func main() {
	info := sdk.FromEnv()
	if len(os.Args) == 2 && os.Args[1] == "--review-read-stages" {
		os.Exit(reviewReadStages(info, os.Stdout))
	}
	if len(os.Args) == 2 && os.Args[1] == "--review-diagnose-bindings" {
		os.Exit(reviewDiagnoseBindings(info, os.Stdout))
	}
	if info.ServiceIdentifier == "" || info.InstanceID == "" {
		slog.Error("CONNECTOR_SERVICE_IDENTIFIER and CONNECTOR_INSTANCE_ID are required")
		os.Exit(1)
	}
	h := newHandler(info)
	server := sdk.NewServer(info, h)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	h.startReviewStages(ctx)
	go h.runTelemetry(ctx)
	go startReconciliation(ctx, server.Platform(), h)
	if err := server.Run(ctx); err != nil {
		slog.Error("connector stopped", "error", err)
		os.Exit(1)
	}
}
