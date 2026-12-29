package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"strings"
	"time"

	sdk "github.com/thingspanel/device-connector-sdk-go"
)

func startReconciliation(ctx context.Context, platform *sdk.PlatformClient, h *handler) {
	if h.info.BackendURL == "" {
		slog.Warn("binding reconciliation disabled: THINGSPANEL_BACKEND_URL is empty")
		return
	}
	interval := 60 * time.Second
	if raw := strings.TrimSpace(getenv("SERVICE_SYNC_INTERVAL")); raw != "" {
		if d, e := time.ParseDuration(raw); e == nil && d >= 5*time.Second {
			interval = d
		}
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := reconcileOnce(ctx, platform, h); err != nil {
			if sdk.IsAuthFailure(err) {
				slog.Error("netatmo_stage=managed-rejected")
				current, _ := h.snapshot()
				for id := range current {
					_ = h.OnDeviceDelete(ctx, sdk.DeviceDeleteRequest{DeviceID: id})
				}
				return
			}
			slog.Warn("netatmo_stage=managed-unavailable")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-h.reconcile:
		}
	}
}

func reconcileOnce(ctx context.Context, _ *sdk.PlatformClient, h *handler) error {
	rows, err := h.runtimeBindings(ctx)
	if err != nil {
		current, _ := h.snapshot()
		if len(current) > 0 {
			h.stages.inventoryCleared.Add(1)
		}
		for id := range current {
			_ = h.OnDeviceDelete(ctx, sdk.DeviceDeleteRequest{DeviceID: id})
		}
		return err
	}
	previous, _ := h.snapshot()
	if len(rows) == 0 && len(previous) != 0 {
		h.stages.inventoryCleared.Add(1)
		slog.Info("netatmo_stage=managed-inventory-empty")
	} else if len(rows) > 0 && len(previous) == 0 {
		h.stages.inventoryBound.Add(1)
		slog.Info("netatmo_stage=managed-inventory-bound")
	}
	seen := map[string]bool{}
	for _, binding := range rows {
		h.applyBinding(binding.DeviceID, binding.Username)
		seen[binding.DeviceID] = true
	}
	current, _ := h.snapshot()
	for id := range current {
		if !seen[id] {
			_ = h.OnDeviceDelete(ctx, sdk.DeviceDeleteRequest{DeviceID: id})
		}
	}
	return nil
}
func sameConfig(a, b map[string]any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
func getenv(k string) string { return strings.TrimSpace(os.Getenv(k)) }
