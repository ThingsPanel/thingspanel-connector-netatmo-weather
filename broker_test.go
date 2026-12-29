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

	mqtt "github.com/eclipse/paho.mqtt.golang"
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
			case 9:
				w.WriteHeader(503)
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
	mode.Store(9)
	if e := reconcileOnce(ctx, nil, h); e == nil || sdk.IsAuthFailure(e) {
		t.Fatal("temporary unavailable incorrectly stopped identity")
	}
	if cfg, _ := h.snapshot(); len(cfg) != 0 {
		t.Fatal("unhealthy inventory retained binding")
	}
	mode.Store(0)
	if e := reconcileOnce(ctx, nil, h); e != nil {
		t.Fatal("same identity did not recover", e)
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
	info := sdk.ConnectorInfo{ServiceIdentifier: "netatmo-weather", InstanceID: "netatmo-weather-1", BackendURL: url, RuntimeToken: tok, MQTTBroker: getenv("TP_NETATMO_FIXTURE_MQTT")}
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
	if info.MQTTBroker != "" {
		if info.MQTTBroker != "tcp://127.0.0.1:18883" {
			t.Fatal("isolated fixture only")
		}
		received := make(chan []byte, 2)
		observer := mqtt.NewClient(mqtt.NewClientOptions().AddBroker(info.MQTTBroker).SetClientID("isolated-netatmo-observer"))
		if x := observer.Connect(); !x.WaitTimeout(5*time.Second) || x.Error() != nil {
			t.Fatal("MQTT connection")
		}
		defer observer.Disconnect(250)
		if x := observer.Subscribe("devices/telemetry", 1, func(_ mqtt.Client, m mqtt.Message) { received <- append([]byte(nil), m.Payload()...) }); !x.WaitTimeout(5*time.Second) || x.Error() != nil {
			t.Fatal("MQTT subscribe")
		}
		// First authorized binding must wake sampling now rather than wait 15 min.
		runCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		go h.runTelemetry(runCtx)
		select {
		case raw := <-received:
			var fields map[string]any
			if json.Unmarshal(raw, &fields) != nil || fields["temperature_c"] != 21.5 || fields["humidity_pct"] != 47.0 || len(fields) != 3 {
				t.Fatal("actual MQTT payload")
			}
			if _, e := time.Parse(time.RFC3339Nano, fields["observed_at"].(string)); e != nil {
				t.Fatal("timestamp")
			}
		case <-time.After(8 * time.Second):
			t.Fatal("first binding did not publish immediately")
		}
		h.publishTelemetry(ctx)
		select {
		case <-received:
			t.Fatal("duplicate/too fast provider poll")
		case <-time.After(300 * time.Millisecond):
		}
		t.Log("PASS real MQTT broker receives bound station first readings immediately; repeated sync does not resample")
	}
	t.Log("PASS exact connector SDK binary against actual backend managed identity and TLS PG/Redis fixture, 21.5 C / 47 percent humidity, bound inventory and foreign rejection")
}

func TestInitialPollScheduling(t *testing.T) {
	h := newHandler(sdk.ConnectorInfo{})
	h.applyBinding("device", "username")
	select {
	case <-h.telemetryWake:
	default:
		t.Fatal("no initial wake")
	}
	now := time.Now()
	if !h.reservePoll("device", "username", now) || h.reservePoll("device", "username", now.Add(time.Minute)) {
		t.Fatal("poll interval")
	}
	h.applyBinding("device", "username")
	select {
	case <-h.telemetryWake:
		t.Fatal("repeat inventory woke provider")
	default:
	}
	if !h.reservePoll("device", "username", now.Add(15*time.Minute)) {
		t.Fatal("poll did not resume")
	}
	_ = h.OnDeviceDelete(context.Background(), sdk.DeviceDeleteRequest{DeviceID: "device"})
	if h.reservePoll("device", "username", now.Add(time.Hour)) {
		t.Fatal("removed binding polled")
	}
	// A temporary empty inventory or credential rebind must not reset the
	// recent vendor budget for this same immutable device.
	h.applyBinding("device", "new-authorized-username")
	if h.pollDue("device", "new-authorized-username", now.Add(16*time.Minute)) || h.reservePoll("device", "new-authorized-username", now.Add(16*time.Minute)) {
		t.Fatal("rebind reset provider rate limit")
	}
	if !h.reservePoll("device", "new-authorized-username", now.Add(30*time.Minute)) {
		t.Fatal("valid binding did not resume after rate window")
	}
}
