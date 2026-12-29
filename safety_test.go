package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	sdk "github.com/thingspanel/device-connector-sdk-go"
)

func TestUntrustedPlatformCredentialsFailClosed(t *testing.T) {
	ctx := context.Background()
	h := newHandler(sdk.ConnectorInfo{})
	fixture := map[string]any{"station_id": sta, "access_token": "synthetic-plaintext-never-store", "authorized": "yes", "remote_id": sta}
	raw, _ := json.Marshal(fixture)
	form, err := h.FormConfig(ctx)
	if err != nil { t.Fatal(err) }
	b, _ := json.Marshal(form)
	if strings.Contains(string(b), "access_token") { t.Fatal("insecure token input exposed") }
	start := time.Now()
	if _, err = h.ListDevices(ctx, sdk.DeviceListRequest{Voucher: string(raw)}); err == nil { t.Fatal("untrusted voucher accepted") }
	if err = h.OnDeviceAdd(ctx, sdk.DeviceAddRequest{DeviceID: "fixture", DeviceConfig: fixture, AccessToken: "synthetic-broker-token"}); err == nil { t.Fatal("unsafe binding accepted") }
	if err = h.OnConfigUpdate(ctx, sdk.ConfigUpdateRequest{DeviceID: "fixture", DeviceConfig: fixture}); err == nil { t.Fatal("unsafe config accepted") }
	h.publishTelemetry(ctx)
	if err = reconcileOnce(ctx, nil, h); err != nil { t.Fatal(err) }
	cfg, token := h.snapshot()
	if len(cfg) != 0 || len(token) != 0 { t.Fatal("credentials retained") }
	if time.Since(start) > time.Second { t.Fatal("blocked callback unexpectedly attempted I/O") }
}
