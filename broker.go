package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strings"
	"time"

	sdk "github.com/thingspanel/device-connector-sdk-go"
)

const listPath = "/api/v1/plugin/netatmo/bindings"
const pollPath = "/api/v1/plugin/netatmo/poll"

var deviceIDPattern = regexp.MustCompile(`^[a-zA-Z0-9-]{1,36}$`)

type binding struct {
	DeviceID string `json:"device_id"`
	Username string `json:"mqtt_username"`
}

func (binding) String() string   { return "[private device binding]" }
func (binding) GoString() string { return "[private device binding]" }

type sample struct {
	ObservedAt time.Time           `json:"observed_at"`
	Values     map[string]*float64 `json:"values"`
}

func strictDecode(raw json.RawMessage, out any) error {
	if len(raw) == 0 || len(raw) > 262144 {
		return fmt.Errorf("invalid broker payload")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e := d.Decode(out); e != nil || d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("invalid broker payload")
	}
	return nil
}
func goodUsername(s string) bool {
	return len(s) > 0 && len(s) <= 128 && strings.IndexFunc(s, func(r rune) bool { return r <= 32 || r == 127 }) < 0
}
func (h *handler) runtimeBindings(ctx context.Context) ([]binding, error) {
	if !h.managed || h.broker == nil {
		return nil, fmt.Errorf("native broker not enabled")
	}
	raw, e := h.broker.Post(ctx, listPath, struct{}{})
	if e != nil {
		return nil, e
	}
	var list []binding
	if e = strictDecode(raw, &list); e != nil || list == nil || len(list) > 256 {
		return nil, fmt.Errorf("binding inventory invalid")
	}
	seen := map[string]bool{}
	for _, v := range list {
		if !deviceIDPattern.MatchString(v.DeviceID) || !goodUsername(v.Username) || seen[v.DeviceID] {
			return nil, fmt.Errorf("binding inventory invalid")
		}
		seen[v.DeviceID] = true
	}
	return list, nil
}
func (h *handler) poll(ctx context.Context, id string) (sample, error) {
	var out sample
	if !h.managed || h.broker == nil || !deviceIDPattern.MatchString(id) {
		return out, fmt.Errorf("native broker unavailable")
	}
	h.mu.RLock()
	_, bound := h.bound[id]
	h.mu.RUnlock()
	if !bound {
		return out, fmt.Errorf("device not bound")
	}
	raw, e := h.broker.Post(ctx, pollPath, map[string]string{"device_id": id})
	if e != nil {
		var pe *sdk.PlatformError
		if errors.As(e, &pe) && pe.Status == 409 && pe.Code == "NETATMO_CREDENTIAL_ROTATED" {
			return out, fmt.Errorf("credential refreshed; next scheduled poll")
		}
		return out, e
	}
	if e = strictDecode(raw, &out); e != nil || out.ObservedAt.Before(time.Now().Add(-30*time.Minute)) || out.ObservedAt.After(time.Now().Add(time.Minute)) || len(out.Values) == 0 || len(out.Values) > 5 {
		return sample{}, fmt.Errorf("invalid broker readings")
	}
	limits := map[string][2]float64{"temperature_c": {-80, 100}, "humidity_pct": {0, 100}, "co2_ppm": {0, 100000}, "pressure_hpa": {0, 2000}, "noise_db": {0, 150}}
	for k, v := range out.Values {
		bound, ok := limits[k]
		if !ok || v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) || *v < bound[0] || *v > bound[1] {
			return sample{}, fmt.Errorf("invalid broker readings")
		}
	}
	return out, nil
}
