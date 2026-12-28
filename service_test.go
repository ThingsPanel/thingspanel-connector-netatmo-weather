package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const sta = "02:00:00:00:00:01"

func cfg() map[string]any {
	return map[string]any{"station_id": sta, "access_token": "synthetic-owner-token", "authorized": "yes"}
}
func TestWeather(t *testing.T) {
	for _, tc := range []struct {
		name, station, reachable, readonly, status, temperature string
		age                                                     time.Duration
		good                                                    bool
	}{
		{"ok", sta, "true", "false", "ok", "21.5", 0, true},
		{"different", "02:00:00:00:00:02", "true", "false", "ok", "21.5", 0, false},
		{"offline", sta, "false", "false", "ok", "21.5", 0, false},
		{"guest", sta, "true", "true", "ok", "21.5", 0, false},
		{"expired", sta, "true", "false", "ok", "21.5", time.Hour, false},
		{"bad-metric", sta, "true", "false", "ok", "null", 0, false},
		{"vendor-error", sta, "true", "false", "error", "21.5", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, e := newServiceClient(cfg())
			if e != nil {
				t.Fatal(e)
			}
			if !strings.HasPrefix(c.endpoint, "https://api.netatmo.com/") {
				t.Fatal("wrong host")
			}
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/api/getstationsdata" || r.URL.Query().Get("device_id") != sta || r.URL.Query().Get("get_favorites") != "false" || r.Header.Get("Authorization") != "Bearer synthetic-owner-token" {
					t.Error("request contract")
					w.WriteHeader(400)
					return
				}
				fmt.Fprintf(w, `{"status":%q,"body":{"devices":[{"_id":%q,"type":"NAMain","reachable":%s,"read_only":%s,"dashboard_data":{"time_utc":%d,"Temperature":%s,"Humidity":40},"modules":[{"_id":"02:00:00:00:00:03"}]}]}}`, tc.status, tc.station, tc.reachable, tc.readonly, time.Now().Add(-tc.age).Unix(), tc.temperature)
			}))
			defer srv.Close()
			c.endpoint = srv.URL + "/api/getstationsdata"
			c.http = srv.Client()
			ds, e := c.devices(context.Background())
			if (e == nil) != tc.good {
				t.Fatalf("good=%v error=%v", tc.good, e)
			}
			if tc.good && (len(ds) != 1 || ds[0].ID != sta || ds[0].Values["temperature_c"] != 21.5) {
				t.Fatal("bad measurement")
			}
		})
	}
}
func TestRequireOwner(t *testing.T) {
	p := cfg()
	p["authorized"] = "no"
	if _, e := newServiceClient(p); e == nil {
		t.Fatal("unapproved")
	}
	p = cfg()
	p["station_id"] = "https://example.com"
	if _, e := newServiceClient(p); e == nil {
		t.Fatal("unexpected identity")
	}
}
