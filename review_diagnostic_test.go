package main

import (
	"bytes"
	"testing"

	sdk "github.com/thingspanel/device-connector-sdk-go"
)

func TestReviewDiagnosticDisabledByDefault(t *testing.T) {
	t.Setenv("NETATMO_NATIVE_BROKER_REVIEW", "true")
	t.Setenv("NETATMO_ISOLATED_DIAGNOSTIC", "")
	info := sdk.ConnectorInfo{ServiceIdentifier: "netatmo-weather", BackendURL: "http://backend:9999", MQTTBroker: "tcp://mosquitto:1883"}
	var out bytes.Buffer
	if got := reviewDiagnoseBindings(info, &out); got != 2 || out.Len() != 0 {
		t.Fatal("diagnostic must require explicit local review flag")
	}
	t.Setenv("NETATMO_ISOLATED_DIAGNOSTIC", "true")
	info.BackendURL = "https://not-lab.invalid"
	if got := reviewDiagnoseBindings(info, &out); got != 2 || out.Len() != 0 {
		t.Fatal("diagnostic must reject arbitrary endpoints")
	}
}
