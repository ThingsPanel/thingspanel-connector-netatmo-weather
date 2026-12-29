package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	sdk "github.com/thingspanel/device-connector-sdk-go"
)

// Fixed, no-payload counters exist only in the explicitly enabled disposable
// review profile. The listener is process-local loopback, not a public SDK
// route. Never expose a token, device ID, provider response, or raw error.
type stageCounters struct {
	inventoryBound, inventoryCleared, pollStarted, pollDenied, pollUnavailable, pollSucceeded, pollDiscarded, publishFailed, publishConfirmed, statusConfirmed atomic.Uint64
}

func (s *stageCounters) render(w io.Writer) {
	for _, row := range []struct {
		name  string
		count *atomic.Uint64
	}{
		{"inventory-bound", &s.inventoryBound}, {"inventory-cleared", &s.inventoryCleared},
		{"poll-started", &s.pollStarted}, {"poll-denied", &s.pollDenied}, {"poll-unavailable", &s.pollUnavailable},
		{"poll-succeeded", &s.pollSucceeded}, {"poll-discarded", &s.pollDiscarded},
		{"publish-failed", &s.publishFailed}, {"publish-confirmed", &s.publishConfirmed}, {"status-confirmed", &s.statusConfirmed},
	} {
		fmt.Fprintf(w, "DIAG active-%s %d\n", row.name, row.count.Load())
	}
}

func reviewStagesEnabled(info sdk.ConnectorInfo) bool {
	return getenv("NETATMO_NATIVE_BROKER_REVIEW") == "true" &&
		info.ServiceIdentifier == "netatmo-weather" && info.BackendURL == "http://backend:9999" &&
		info.MQTTBroker == "tcp://mosquitto:1883" && os.Getenv("NETATMO_ISOLATED_DIAGNOSTIC") == "true"
}

const reviewStagesAddress = "127.0.0.1:19001"

func (h *handler) startReviewStages(ctx context.Context) {
	if !reviewStagesEnabled(h.info) {
		return
	}
	ln, err := net.Listen("tcp4", reviewStagesAddress)
	if err != nil {
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stages", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		h.stages.render(w)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second, WriteTimeout: 2 * time.Second}
	go func() { <-ctx.Done(); _ = srv.Close() }()
	go func() { _ = srv.Serve(ln) }()
}

func reviewReadStages(info sdk.ConnectorInfo, out io.Writer) int {
	if !reviewStagesEnabled(info) {
		return 2
	}
	// A dedicated direct loopback transport, no global proxy or redirection.
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	resp, err := client.Get("http://" + reviewStagesAddress + "/stages")
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	_, err = io.Copy(out, io.LimitReader(resp.Body, 1024))
	if err != nil {
		return 1
	}
	return 0
}
