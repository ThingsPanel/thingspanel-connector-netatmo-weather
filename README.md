# ThingsPanel Netatmo Weather – native private broker review

**Unreleased review candidate.** Supports owner-authorized weather station observations via ThingsPanel managed native broker, not direct provider-token vouchers; no Home Assistant or other bridge. The review gate `NETATMO_NATIVE_BROKER_REVIEW=false` must remain disabled in current stock CE. Matching backend PR329 with actual signed managed installation, protected app policy, native OAuth Connect and internal-only runtime API is required. Do not enter a provider access/refresh token, client secret or device credentials in the access voucher; the direct path has been removed. Generic SDK discovery stays fail-closed; the matching native owner flow supplies authorized discovery and import. No production image or market submission.

The connector uses the pinned SDK v1.1.0 managed identity and `/api/v1/plugin/netatmo/bindings` + `/poll`, never fetches generic voucher-bearing access lists. Only exact active bound device IDs and existing MQTT usernames plus bounded five measurements are returned by the private backend broker. Broker rotates provider credentials; no token enters connector. A rotated response is not retried immediately, and unknown/invalid sample never falsely claims physical device online or publishes stale values. Missing/invalid/revoked inventory clears local bindings; callbacks cannot mint a new binding. Polls 15 minutes, no control. Config change and delete disconnect. SDK rejects redirects and backend must be installed via signed trusted catalog.

The user's browser Connect UI is separately reviewed by ThingsPanel frontend PR467. The internal runtime routes are mounted only by the matching opt-in candidate backend; the outer gateway denies public access. Production signed catalog change, real provider login, authorized station, unattended platform acceptance and independent review are still required. No physical device test, commercial rights or official release claimed.

### Native authorization review and validation status

The weather-only candidate is deliberately disabled unless both the matching reviewed platform and this connector are explicitly configured. The current pilot's server operator must pre-authorize the tenant, access point, vendor application and exact station in a protected file; this is not general self-service onboarding. Use the ThingsPanel native browser Connect then Add weather station (no Home Assistant or manual OAuth token voucher). The app secret and rotating tokens stay at the trusted backend. The connector receives only the current scoped readings and its device MQTT username.

The independent CI fixture `.github/workflows/review-netatmo-native-ce.yml` runs on a disposable runner using the signed official Linux AMD64 Agent, a one-time lab trust key and matching reviewed Community/Encore backend. The fixed vendor host is mapped only inside the isolated Docker network to a synthetic HTTPS weather fixture with a temporary CA; never use actual Netatmo credentials or publish the resulting catalog. CI verifies native login, exact owner permissions, bind/import and duplicate reconciliation, actual owner broker telemetry/current history and deletion. An actual [isolated acceptance run 52566192014](https://github.com/ThingsPanel/thingspanel-connector-netatmo-weather/actions/runs/52566192014) passed these checks with connector commit `a852e5e25394ef646ec34b8313bf22af984c31a7` and backend `8e332d469094c712719198c6f12be672c8b9712e`. However that lab explicitly waited for the broker health after the scope update and restarted the same Agent-created container. It therefore does **not** yet prove unattended recovery or new data after reconnection. The next test requires the official automatic scope watcher, no manual connector restart, the unchanged 15-minute polling budget, and a genuinely newer stored sample after reauthorization. Real authorized vendor account and physical-device acceptance remain separate release requirements.

### Optional native device model (review only)

The six-field [NAMain device model draft](docs/netatmo-namain/native-create-draft.json)
maps the connector's actual five numeric measurements and RFC3339 observation
timestamp with read/observe access, never write. See the Chinese [setup and
configuration guide](docs/netatmo-namain/GUIDE.md). The review workflow now tests
the actual native create/publish/device-configuration binding APIs on the same
imported device and checks the association persists after explicit reconnect.
No template snapshot is fabricated or sent to the market. The current results
remain pending until a real model-bound acceptance passes.
