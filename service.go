package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	mqtt "github.com/eclipse/paho.mqtt.golang"
	sdk "github.com/thingspanel/device-connector-sdk-go"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type remoteDevice struct {
	ID, Name  string
	Values    map[string]any
	UpdatedAt time.Time
}

var stationRE = regexp.MustCompile("^[0-9a-fA-F]{2}(:[0-9a-fA-F]{2}){5}$")

type serviceClient struct {
	token, station string
	http           *http.Client
	endpoint       string
}

func newServiceClient(cfg map[string]any) (*serviceClient, error) {
	t, id := value(cfg, "access_token"), strings.ToLower(value(cfg, "station_id"))
	if !stationRE.MatchString(id) || len(t) < 8 || len(t) > 4096 || strings.ContainsAny(t, "\r\n") || value(cfg, "authorized") != "yes" {
		return nil, fmt.Errorf("owner-authorized read_station token and station MAC required")
	}
	return &serviceClient{token: t, station: id, endpoint: "https://api.netatmo.com/api/getstationsdata", http: &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

type metricSpec struct {
	vendor, key string
	min, max    float64
}

var metrics = []metricSpec{
	{"Temperature", "temperature_c", -80, 100}, {"Humidity", "humidity_pct", 0, 100}, {"CO2", "co2_ppm", 0, 100000}, {"Pressure", "pressure_hpa", 0, 2000}, {"Noise", "noise_db", 0, 150},
}

func (c *serviceClient) devices(ctx context.Context) ([]remoteDevice, error) {
	u, e := url.Parse(c.endpoint)
	if e != nil {
		return nil, fmt.Errorf("invalid API endpoint")
	}
	q := u.Query()
	q.Set("device_id", c.station)
	q.Set("get_favorites", "false")
	u.RawQuery = q.Encode()
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if e != nil {
		return nil, fmt.Errorf("request failed")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	resp, e := c.http.Do(req)
	if e != nil {
		return nil, fmt.Errorf("vendor request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("vendor HTTP %d", resp.StatusCode)
	}
	raw, e := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
	if e != nil || len(raw) > 2<<20 {
		return nil, fmt.Errorf("response too large")
	}
	var out struct {
		Status string `json:"status"`
		Body   struct {
			Devices []struct {
				ID        string                     `json:"_id"`
				Type      string                     `json:"type"`
				Reachable *bool                      `json:"reachable"`
				ReadOnly  bool                       `json:"read_only"`
				Favorite  bool                       `json:"favorite"`
				Dashboard map[string]json.RawMessage `json:"dashboard_data"`
			} `json:"devices"`
		} `json:"body"`
	}
	if json.Unmarshal(raw, &out) != nil || out.Status != "ok" {
		return nil, fmt.Errorf("invalid response")
	}
	var found []remoteDevice
	for _, d := range out.Body.Devices {
		if strings.ToLower(d.ID) != c.station {
			continue
		}
		if d.Type != "NAMain" || d.ReadOnly || d.Favorite || d.Reachable == nil || !*d.Reachable {
			return nil, fmt.Errorf("station not owner-accessible or reachable")
		}
		var stamp int64
		if json.Unmarshal(d.Dashboard["time_utc"], &stamp) != nil || stamp <= 0 {
			return nil, fmt.Errorf("invalid timestamp")
		}
		at := time.Unix(stamp, 0).UTC()
		now := time.Now()
		if at.Before(now.Add(-30*time.Minute)) || at.After(now.Add(time.Minute)) {
			return nil, fmt.Errorf("stale or future observation")
		}
		vals := map[string]any{}
		for _, m := range metrics {
			r, ok := d.Dashboard[m.vendor]
			if !ok {
				continue
			}
			var x *float64
			if json.Unmarshal(r, &x) != nil || x == nil || math.IsNaN(*x) || math.IsInf(*x, 0) || *x < m.min || *x > m.max {
				return nil, fmt.Errorf("invalid weather metric")
			}
			vals[m.key] = *x
		}
		if len(vals) == 0 {
			return nil, fmt.Errorf("no supported measures")
		}
		found = append(found, remoteDevice{ID: c.station, Name: "Netatmo Weather Station", Values: vals, UpdatedAt: at})
	}
	if len(found) != 1 {
		return nil, fmt.Errorf("expected exactly one authorized station")
	}
	return found, nil
}

type handler struct {
	info      sdk.ConnectorInfo
	mu        sync.RWMutex
	bound     map[string]map[string]any // platform device ID -> merged service and device config
	tokens    map[string]string
	clients   map[string]mqtt.Client
	reconcile chan struct{}
}

func newHandler(info sdk.ConnectorInfo) *handler {
	return &handler{info: info, bound: map[string]map[string]any{}, tokens: map[string]string{}, clients: map[string]mqtt.Client{}, reconcile: make(chan struct{}, 1)}
}

func (h *handler) FormConfig(context.Context) (sdk.FormConfig, error) {
	return sdk.FormConfig{Schema: map[string]any{"type": "object", "title": "Netatmo Weather 授权接入", "properties": map[string]any{
		"station_id":   map[string]any{"type": "string", "title": "授权气象站 MAC"},
		"access_token": map[string]any{"type": "string", "title": "Owner OAuth read_station access token", "inputType": "password"},

		"authorized": map[string]any{"type": "string", "enum": []string{"yes"}, "title": "Vendor authorization and quota confirmed"},
	}, "required": []string{"station_id", "access_token", "authorized"}, "x-order": []string{"station_id", "access_token", "authorized"}}}, nil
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

func (h *handler) ListDevices(ctx context.Context, req sdk.DeviceListRequest) (sdk.DeviceListResponse, error) {
	var cfg map[string]any
	if err := json.Unmarshal([]byte(req.Voucher), &cfg); err != nil {
		return sdk.DeviceListResponse{}, fmt.Errorf("invalid access-point voucher")
	}
	c, err := newServiceClient(cfg)
	if err != nil {
		return sdk.DeviceListResponse{}, err
	}
	items, err := c.devices(ctx)
	if err != nil {
		return sdk.DeviceListResponse{}, err
	}
	list := make([]sdk.DiscoveredDevice, 0, len(items))
	for _, d := range items {
		if strings.TrimSpace(d.ID) == "" {
			continue
		}
		externalNumber := deviceNumber(d.ID)
		list = append(list, sdk.DiscoveredDevice{DeviceName: d.Name, DeviceNumber: externalNumber, Description: "Owner-authorized indoor weather station", ProtocolConfig: marshal(map[string]any{"remote_id": d.ID, "device_number": externalNumber}), AdditionalInfo: marshal(map[string]any{})})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].DeviceNumber < list[j].DeviceNumber })
	page, size := req.Page, req.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 10
	}
	if size > 100 {
		size = 100
	}
	if page > len(list)+1 {
		page = len(list) + 1
	}
	start := (page - 1) * size
	end := start + size
	if start > len(list) {
		start = len(list)
	}
	if end > len(list) {
		end = len(list)
	}
	return sdk.DeviceListResponse{Total: len(list), List: list[start:end]}, nil
}

func (h *handler) OnDeviceAdd(_ context.Context, req sdk.DeviceAddRequest) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.tokens[req.DeviceID] != req.AccessToken {
		if client := h.clients[req.DeviceID]; client != nil {
			client.Disconnect(250)
		}
		delete(h.clients, req.DeviceID)
	}
	h.bound[req.DeviceID] = clone(req.DeviceConfig)
	h.tokens[req.DeviceID] = req.AccessToken
	return nil
}
func (h *handler) OnConfigUpdate(_ context.Context, req sdk.ConfigUpdateRequest) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.bound[req.DeviceID] = clone(req.DeviceConfig)
	return nil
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
func deviceNumber(id string) string {
	sum := sha256.Sum256([]byte(id))
	return "netatmo-" + hex.EncodeToString(sum[:16])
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
	ticker := time.NewTicker(900 * time.Second)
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
		}
	}
}

func (h *handler) publishTelemetry(ctx context.Context) {
	if h.info.MQTTBroker == "" {
		return
	}
	configs, tokens := h.snapshot()
	for deviceID, cfg := range configs {
		client, err := newServiceClient(cfg)
		if err != nil {
			h.publishOffline(deviceID, cfg, tokens[deviceID])
			continue
		}
		devices, err := client.devices(ctx)
		if err != nil {
			h.publishOffline(deviceID, cfg, tokens[deviceID])
			continue
		}
		remoteID := value(cfg, "remote_id")
		var found *remoteDevice
		for i := range devices {
			if devices[i].ID == remoteID {
				found = &devices[i]
				break
			}
		}
		if found == nil {
			h.publishOffline(deviceID, cfg, tokens[deviceID])
			continue
		}
		m := h.mqttClient(deviceID, tokens[deviceID])
		if m == nil {
			continue
		}
		values := found.Values
		values["observed_at"] = found.UpdatedAt.UTC().Format(time.RFC3339Nano)
		payload, err := json.Marshal(values)
		if err != nil {
			continue
		}
		h.mu.Lock()
		if !sameConfig(h.bound[deviceID], cfg) || h.tokens[deviceID] != tokens[deviceID] {
			h.mu.Unlock()
			continue
		}
		t := m.Publish("devices/telemetry", 1, false, payload)
		if !t.WaitTimeout(5*time.Second) || t.Error() != nil {
			h.mu.Unlock()
			continue
		}
		st := m.Publish("devices/status/"+deviceID, 1, false, []byte("1"))
		st.WaitTimeout(5 * time.Second)
		h.mu.Unlock()
	}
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
		return nil
	}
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
