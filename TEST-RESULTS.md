2026-12-28: Go 1.23.12 synthetic TLS tests: 2 top-level tests including 7 vendor response scenarios PASS; Go vet PASS. Tests assert exact GET path, station scope and bearer header; reject foreign station, unreachable, read-only, stale, invalid metric, error status, missing owner acknowledgment. No real device/account, no full CE test. Cross-architecture builds recorded separately after completion.
Linux amd64 and arm64 CGO_ENABLED=0 static builds PASS (Go 1.23.12). SHA256 binary evidence:
b151ff9f2ebee56ce8bf2ec9000c3ed1632d1c8dbfa9c6640d18af418717033a  /tmp/netatmo-amd64
a357b3840670aa25fbb1e1d1c2703d5589e4bc7e4d43e32c2cdd692bea3d8e65  /tmp/netatmo-arm64
