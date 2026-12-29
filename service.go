package main

import (
	"context"

	"encoding/json"
	"fmt"
	mqtt "github.com/eclipse/paho.mqtt.golang"
	sdk "github.com/thingspanel/device-connector-sdk-go"
	"log/slog"

	"strings"
	"sync"
	"time"
)

type handler struct {
	info          sdk.ConnectorInfo
	mu            sync.RWMutex
	bound         map[string]map[string]any // platform device ID -> merged service and device config
	tokens        map[string]string
	clients       map[string]mqtt.Client
	reconcile     chan struct{}
	telemetryWake chan struct{}
	nextPoll      map[string]time.Time
	broker        *sdk.PlatformClient
	managed       bool
	stages        stageCounters
}

func newHandler(info sdk.ConnectorInfo) *handler {
	return &handler{info: info, bound: map[string]map[string]any{}, tokens: map[string]string{}, clients: map[string]mqtt.Client{}, reconcile: make(chan struct{}, 1), telemetryWake: make(chan struct{}, 1), nextPoll: map[string]time.Time{}, broker: sdk.NewPlatformClient(info, nil), managed: getenv("NETATMO_NATIVE_BROKER_REVIEW") == "true" && info.ServiceIdentifier == "netatmo-weather"}
}

func (h *handler) FormConfig(context.Context) (sdk.FormConfig, error) {
	return sdk.FormConfig{Schema: map[string]any{"type": "object", "title": "Netatmo Weather (native Connect)", "description": "Use ThingsPanel Netatmo Connect; never enter provider OAuth tokens or credentials in a voucher.", "properties": map[string]any{}}}, nil
}
func (h *handler) FormConfigFor(ctx context.Context, req sdk.FormConfigRequest) (sdk.FormConfig, error) {
	if req.FormType == "CFG" {
		return sdk.FormConfig{Schema: map[string]any{
			"type": "object", "title": "Netatmo Weather 设备配置", "properties": map[string]any{},
		}}, nil
	}
	return h.FormConfig(ctx)
}

func (h *handler) RawFormDataFor(_ context.Context, req sdk.FormConfigRequest) (any, bool, error) {
	if req.FormType == "VCRT" {
		return map[string]any{}, true, nil
	}
	return nil, false, nil
}

// Discovery stays fail-closed until the native browser owner-specific discovery
// endpoint is integrated. Do not use the legacy voucher or invent a station.
func (h *handler) ListDevices(context.Context, sdk.DeviceListRequest) (sdk.DeviceListResponse, error) {
	return sdk.DeviceListResponse{}, fmt.Errorf("owner-scoped native discovery is required")
}

// SDK callbacks are not the authority for secret bindings. Only current
// authenticated runtime inventory can add or update an MQTT binding.
func (h *handler) OnDeviceAdd(ctx context.Context, req sdk.DeviceAddRequest) error {
	_ = h.OnEvent(ctx, sdk.EventNotification{})
	return fmt.Errorf("native runtime inventory required")
}
func (h *handler) OnConfigUpdate(ctx context.Context, req sdk.ConfigUpdateRequest) error {
	_ = h.OnDeviceDelete(ctx, sdk.DeviceDeleteRequest{DeviceID: req.DeviceID})
	_ = h.OnEvent(ctx, sdk.EventNotification{})
	return fmt.Errorf("native runtime inventory required")
}
func (h *handler) applyBinding(deviceID, username string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	previous, exists := h.tokens[deviceID]
	if !exists || previous != username {
		if client := h.clients[deviceID]; client != nil {
			client.Disconnect(250)
		}
		delete(h.clients, deviceID)
		select {
		case h.telemetryWake <- struct{}{}:
		default:
		}
	}
	h.bound[deviceID] = map[string]any{"device_id": deviceID}
	h.tokens[deviceID] = username
}
func (h *handler) OnDeviceDelete(_ context.Context, req sdk.DeviceDeleteRequest) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.bound, req.DeviceID)
	delete(h.tokens, req.DeviceID)
	if c := h.clients[req.DeviceID]; c != nil {
		c.Disconnect(250)
	}
	delete(h.clients, req.DeviceID)
	return nil
}
func (h *handler) OnEvent(context.Context, sdk.EventNotification) error {
	select {
	case h.reconcile <- struct{}{}:
	default:
	}
	return nil
}

func value(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	s, _ := m[k].(string)
	return strings.TrimSpace(s)
}
func marshal(v any) string { b, _ := json.Marshal(v); return string(b) }
func clone(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}
func (h *handler) snapshot() (map[string]map[string]any, map[string]string) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	cfg := map[string]map[string]any{}
	tok := map[string]string{}
	for id, c := range h.bound {
		cfg[id] = clone(c)
		tok[id] = h.tokens[id]
	}
	return cfg, tok
}

func (h *handler) runTelemetry(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			h.mu.Lock()
			for _, c := range h.clients {
				c.Disconnect(250)
			}
			h.mu.Unlock()
			return
		case <-ticker.C:
			h.publishTelemetry(ctx)
		case <-h.telemetryWake:
			h.publishTelemetry(ctx)
		}
	}
}

func (h *handler) publishTelemetry(ctx context.Context) {
	if !h.managed || h.info.MQTTBroker == "" {
		return
	}
	configs, tokens := h.snapshot()
	for deviceID, cfg := range configs {
		if !h.pollDue(deviceID, tokens[deviceID], time.Now()) {
			continue
		}
		m := h.mqttClient(deviceID, tokens[deviceID])
		if m == nil || !h.reservePoll(deviceID, tokens[deviceID], time.Now()) {
			continue
		}
		h.stages.pollStarted.Add(1)
		result, err := h.poll(ctx, deviceID)
		if err != nil {
			if sdk.IsAuthFailure(err) {
				h.stages.pollDenied.Add(1)
				slog.Warn("netatmo_stage=weather-poll-denied")
				_ = h.OnDeviceDelete(ctx, sdk.DeviceDeleteRequest{DeviceID: deviceID})
				continue
			}
			h.stages.pollUnavailable.Add(1)
			slog.Warn("netatmo_stage=weather-poll-unavailable")
			// Unknown transport/rotation is not proof the physical station went offline. No stale publish.
			continue
		}
		h.stages.pollSucceeded.Add(1)
		slog.Info("netatmo_stage=weather-poll-succeeded")
		values := map[string]any{}
		for k, v := range result.Values {
			values[k] = *v
		}
		values["observed_at"] = result.ObservedAt.UTC().Format(time.RFC3339Nano)
		payload, err := json.Marshal(values)
		if err != nil {
			continue
		}
		h.mu.Lock()
		if !sameConfig(h.bound[deviceID], cfg) || h.tokens[deviceID] != tokens[deviceID] {
			h.stages.pollDiscarded.Add(1)
			h.mu.Unlock()
			continue
		}
		t := m.Publish("devices/telemetry", 1, false, payload)
		if !t.WaitTimeout(5*time.Second) || t.Error() != nil {
			h.stages.publishFailed.Add(1)
			slog.Warn("netatmo_stage=weather-publish-failed")
			h.mu.Unlock()
			continue
		}
		h.stages.publishConfirmed.Add(1)
		slog.Info("netatmo_stage=weather-publish-confirmed")
		if status := m.Publish("devices/status/"+deviceID, 1, false, []byte("1")); status.WaitTimeout(5*time.Second) && status.Error() == nil {
			h.stages.statusConfirmed.Add(1)
		}
		h.mu.Unlock()
	}
}

// An immutable ledger device ID retains its recent provider call budget even
// across a transient revoked/empty inventory. No telemetry or username survives
// removal. Purge expired reservations and fail closed if churn exhausts the bound.
func (h *handler) pollDue(id, username string, now time.Time) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return username != "" && h.tokens[id] == username && !now.Before(h.nextPoll[id])
}

// The first authorized binding is sampled as soon as the broker admits the
// current device. Reconciliation and repeat clicks cannot bypass the 15min budget.
func (h *handler) reservePoll(id, username string, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if username == "" || h.tokens[id] != username || now.Before(h.nextPoll[id]) {
		return false
	}
	for existing, until := range h.nextPoll {
		if !now.Before(until) {
			delete(h.nextPoll, existing)
		}
	}
	if len(h.nextPoll) >= 4096 {
		return false
	}
	h.nextPoll[id] = now.Add(15 * time.Minute)
	return true
}

func (h *handler) mqttClient(deviceID, token string) mqtt.Client {
	h.mu.Lock()
	defer h.mu.Unlock()
	if token == "" || h.tokens[deviceID] != token {
		return nil
	}
	if client := h.clients[deviceID]; client != nil {
		if client.IsConnected() {
			return client
		}
		client.Disconnect(250)
		delete(h.clients, deviceID)
	}
	opts := mqtt.NewClientOptions().AddBroker(h.info.MQTTBroker).SetClientID("svc-" + deviceID).SetUsername(token).SetConnectTimeout(5 * time.Second).SetAutoReconnect(false)
	c := mqtt.NewClient(opts)
	t := c.Connect()
	if !t.WaitTimeout(6*time.Second) || t.Error() != nil {
		slog.Warn("netatmo_stage=mqtt-connect-failed")
		return nil
	}
	slog.Info("netatmo_stage=mqtt-connected")
	h.clients[deviceID] = c
	return c
}

func (h *handler) publishOffline(id string, cfg map[string]any, token string) {
	m := h.mqttClient(id, token)
	if m == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !sameConfig(h.bound[id], cfg) || h.tokens[id] != token {
		return
	}
	m.Publish("devices/status/"+id, 1, false, []byte("0")).WaitTimeout(5 * time.Second)
}
