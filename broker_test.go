package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/thingspanel/device-connector-sdk-go"
)

const managedToken = "pri_0102030405060708.aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func TestManagedBrokerContract(t *testing.T) {
	t.Setenv("NETATMO_NATIVE_BROKER_REVIEW", "true")
	var listCalls, pollCalls atomic.Int32
	var mode atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+managedToken || r.Header.Get("Content-Type") != "application/json" {
			t.Error("managed request")
			w.WriteHeader(403)
			return
		}
		if r.URL.Path == listPath {
			listCalls.Add(1)
			switch mode.Load() {
			case 1:
				w.WriteHeader(404)
				return
			case 2:
				fmt.Fprint(w, `{"data":[{"device_id":"device-a","mqtt_username":"broker-user","access_token":"do-not-use"}]}`)
				return
			case 3:
				fmt.Fprint(w, `{"data":[]}`)
				return
			case 4:
				w.WriteHeader(403)
				return
			}
			fmt.Fprint(w, `{"data":[{"device_id":"device-a","mqtt_username":"broker-user"}]}`)
			return
		}
		if r.URL.Path != pollPath {
			t.Error("legacy voucher or vendor endpoint called")
			w.WriteHeader(404)
			return
		}
		pollCalls.Add(1)
		var v map[string]string
		if json.NewDecoder(r.Body).Decode(&v) != nil || len(v) != 1 || v["device_id"] != "device-a" {
			t.Error("invalid scope")
			w.WriteHeader(400)
			return
		}
		switch mode.Load() {
		case 5:
			w.WriteHeader(409)
			fmt.Fprint(w, `{"errorCode":"NETATMO_CREDENTIAL_ROTATED"}`)
			return
		case 6:
			fmt.Fprintf(w, `{"data":{"observed_at":%q,"values":{"temperature_c":null}}}`, time.Now().UTC().Format(time.RFC3339Nano))
			return
		case 7:
			fmt.Fprintf(w, `{"data":{"observed_at":%q,"values":{"temperature_c":21.5,"private":1}}}`, time.Now().UTC().Format(time.RFC3339Nano))
			return
		case 8:
			w.WriteHeader(403)
			return
		}
		fmt.Fprintf(w, `{"data":{"observed_at":%q,"values":{"temperature_c":21.5,"humidity_pct":47}}}`, time.Now().UTC().Format(time.RFC3339Nano))
	}))
	defer srv.Close()
	info := sdk.ConnectorInfo{ServiceIdentifier: "netatmo-weather", InstanceID: "netatmo-weather-1", BackendURL: srv.URL, RuntimeToken: managedToken}
	h := newHandler(info)
	h.broker = sdk.NewPlatformClient(info, srv.Client())
	ctx := context.Background()
	if e := reconcileOnce(ctx, nil, h); e != nil {
		t.Fatal(e)
	}
	cfg, tokens := h.snapshot()
	if len(cfg) != 1 || tokens["device-a"] != "broker-user" {
		t.Fatal("exact inventory not applied")
	}
	if sample, e := h.poll(ctx, "device-a"); e != nil || *sample.Values["temperature_c"] != 21.5 {
		t.Fatal("poll failed", e)
	}
	if _, e := h.poll(ctx, "foreign"); e == nil || pollCalls.Load() != 1 {
		t.Fatal("unbound poll reached broker")
	}
	for _, m := range []int32{5, 6, 7, 8} {
		mode.Store(m)
		before := pollCalls.Load()
		if v, e := h.poll(ctx, "device-a"); e == nil || v.Values != nil || pollCalls.Load() != before+1 {
			t.Fatal("bad sample or unexpected retry")
		}
	}
	mode.Store(2)
	if e := reconcileOnce(ctx, nil, h); e == nil {
		t.Fatal("provider secret inventory accepted")
	}
	if cfg, _ := h.snapshot(); len(cfg) != 0 {
		t.Fatal("old binding retained after invalid inventory")
	}
	mode.Store(0)
	if e := reconcileOnce(ctx, nil, h); e != nil {
		t.Fatal(e)
	}
	mode.Store(3)
	if e := reconcileOnce(ctx, nil, h); e != nil {
		t.Fatal(e)
	}
	if cfg, _ := h.snapshot(); len(cfg) != 0 {
		t.Fatal("unbound not reconciled")
	}
	mode.Store(0)
	if e := reconcileOnce(ctx, nil, h); e != nil {
		t.Fatal(e)
	}
	mode.Store(4)
	if e := reconcileOnce(ctx, nil, h); !sdk.IsAuthFailure(e) {
		t.Fatal("auth failure not recognized")
	}
	if cfg, _ := h.snapshot(); len(cfg) != 0 {
		t.Fatal("revoked identity left binding")
	}
	form, _ := h.FormConfig(ctx)
	raw, _ := json.Marshal(form)
	if strings.Contains(string(raw), "access_token") || strings.Contains(string(raw), "client_secret") {
		t.Fatal("unsafe form")
	}
	if _, e := h.ListDevices(ctx, sdk.DeviceListRequest{Voucher: `{"access_token":"legacy-vendor-secret"}`}); e == nil {
		t.Fatal("legacy discovery permitted")
	}
	if e := h.OnDeviceAdd(ctx, sdk.DeviceAddRequest{DeviceID: "foreign", AccessToken: "forged"}); e == nil {
		t.Fatal("direct callback bind accepted")
	}
	t.Setenv("NETATMO_NATIVE_BROKER_REVIEW", "")
	blocked := newHandler(info)
	blocked.broker = sdk.NewPlatformClient(info, srv.Client())
	before := listCalls.Load()
	if _, e := blocked.runtimeBindings(ctx); e == nil || before != listCalls.Load() {
		t.Fatal("default gate failed")
	}
	t.Log("PASS exact SDK managed runtime contract: no vendor tokens, no raw voucher fallback; zero/invalid/revoked inventory clears binding; read-only metrics, rotation no retry")
}

// Invoked by the backend review's disposable real PostgreSQL/Redis fixture.
// No production endpoint or credentials. The parent process provides only the
// synthetic managed token and its ephemeral TLS CA; actual SDK calls the
// exact backend managed identity/binding/poll HTTP adapter.
func TestCrossRepositoryManagedFixture(t *testing.T) {
	url := getenv("TP_NETATMO_FIXTURE_BROKER_URL")
	tok := getenv("TP_NETATMO_FIXTURE_RUNTIME_TOKEN")
	if url == "" || tok == "" {
		t.Skip("requires backend isolated review fixture")
	}
	if !strings.HasPrefix(url, "https://127.0.0.1:") || tok != managedToken {
		t.Fatal("isolated fixture required")
	}
	t.Setenv("NETATMO_NATIVE_BROKER_REVIEW", "true")
	info := sdk.ConnectorInfo{ServiceIdentifier: "netatmo-weather", InstanceID: "netatmo-weather-1", BackendURL: url, RuntimeToken: tok}
	h := newHandler(info)
	ctx := context.Background()
	if e := reconcileOnce(ctx, nil, h); e != nil {
		t.Fatal("actual managed inventory unavailable", e)
	}
	cfg, tokens := h.snapshot()
	device, username := getenv("TP_NETATMO_FIXTURE_DEVICE"), getenv("TP_NETATMO_FIXTURE_MQTT_USERNAME")
	if device == "" {
		device = "device-a"
		username = "device-a-mqtt-username"
	}
	if len(cfg) != 1 || tokens[device] != username {
		t.Fatal("expected exact bound inventory")
	}
	sample, e := h.poll(ctx, device)
	if e != nil || len(sample.Values) != 2 || *sample.Values["temperature_c"] != 21.5 || *sample.Values["humidity_pct"] != 47 {
		t.Fatal("actual broker telemetry unavailable", e)
	}
	if _, e = h.poll(ctx, "device-b"); e == nil {
		t.Fatal("foreign device admitted")
	}
	t.Log("PASS exact connector SDK binary against actual backend managed identity and TLS PG/Redis fixture, 21.5 C / 47 percent humidity, bound inventory and foreign rejection")
}
