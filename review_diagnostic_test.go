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

func TestReviewStageCountersContainOnlyFixedCounts(t *testing.T) {
	var s stageCounters
	s.pollStarted.Add(2)
	s.pollSucceeded.Add(1)
	s.publishFailed.Add(1)
	var out bytes.Buffer
	s.render(&out)
	expected := "DIAG active-inventory-bound 0\nDIAG active-inventory-cleared 0\nDIAG active-poll-started 2\nDIAG active-poll-denied 0\nDIAG active-poll-unavailable 0\nDIAG active-poll-succeeded 1\nDIAG active-poll-discarded 0\nDIAG active-publish-failed 1\nDIAG active-publish-confirmed 0\nDIAG active-status-confirmed 0\n"
	if out.String() != expected {
		t.Fatal("unexpected diagnostic fields")
	}
	t.Setenv("NETATMO_NATIVE_BROKER_REVIEW", "true")
	t.Setenv("NETATMO_ISOLATED_DIAGNOSTIC", "")
	info := sdk.ConnectorInfo{ServiceIdentifier: "netatmo-weather", BackendURL: "http://backend:9999", MQTTBroker: "tcp://mosquitto:1883"}
	if reviewStagesEnabled(info) {
		t.Fatal("production default enabled")
	}
	t.Setenv("NETATMO_ISOLATED_DIAGNOSTIC", "true")
	if !reviewStagesEnabled(info) {
		t.Fatal("explicit isolated profile unavailable")
	}
	info.MQTTBroker = "tcp://elsewhere:1883"
	if reviewStagesEnabled(info) {
		t.Fatal("non-isolated broker permitted")
	}
}
