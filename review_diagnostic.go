package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	sdk "github.com/thingspanel/device-connector-sdk-go"
)

// Run only as an explicit local process in the disposable review profile.
// Does not start the HTTP server, poll the provider, or disclose any bindings,
// credentials, or response body. The production-default gate remains off.
func reviewDiagnoseBindings(info sdk.ConnectorInfo, out io.Writer) int {
	h := newHandler(info)
	if !h.managed || info.BackendURL != "http://backend:9999" || info.MQTTBroker != "tcp://mosquitto:1883" || os.Getenv("NETATMO_ISOLATED_DIAGNOSTIC") != "true" {
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rows, err := h.runtimeBindings(ctx)
	if err != nil {
		var e *sdk.PlatformError
		if errors.As(err, &e) {
			fmt.Fprintf(out, "DIAG runtime-list-status %d\n", e.Status)
		} else if sdk.IsAuthFailure(err) {
			fmt.Fprintln(out, "DIAG runtime-list-auth 0")
		} else {
			fmt.Fprintln(out, "DIAG runtime-list-response 0")
		}
		return 0
	}
	fmt.Fprintln(out, "DIAG runtime-list-status 200")
	fmt.Fprintf(out, "DIAG runtime-list-count %d\n", len(rows))
	// Only a single synthetic station is permitted by this diagnostic. This
	// runs after acceptance has failed in a disposable installation; no
	// telemetry, vendor calls or status messages are emitted.
	if len(rows) == 1 {
		h.applyBinding(rows[0].DeviceID, rows[0].Username)
		client := h.mqttClient(rows[0].DeviceID, rows[0].Username)
		if client == nil {
			fmt.Fprintln(out, "DIAG runtime-mqtt-connect 0")
		} else {
			fmt.Fprintln(out, "DIAG runtime-mqtt-connect 1")
			client.Disconnect(250)
		}
	}
	return 0
}
