# Actual native template portability evidence (isolated, synthetic only)

These are the exact unmodified sanitized JSON artifacts of [CI 52588184436](https://github.com/ThingsPanel/thingspanel-connector-netatmo-weather/actions/runs/52588184436), connector `a9a6f8e861563207d9c97682f69e6846bb71283b`, backend `8e332d469094c712719198c6f12be672c8b9712e`. They were captured by the real platform template publish/install APIs, with only the market and vendor service replaced by isolated fixtures.

- `template-captured.json` SHA256 4c9fd56f7ad685378a5cea5b8be79462d76035eab0531f1e56dbfb179491cc25
- `template-import-summary.json` SHA256 73a0a8de5e088048804e381f110552096259d1ee9f1cfb5a3da004946fc43d1a
- CI acceptance.txt SHA256 812feca3919a29cf9b5df443ad9bfdc5cedb8dcd9331cd9861b72dfbc4d41829

The installation accepted the actual encoded native dependency/checksum, created a new native model in an independent tenant with the identical six observation fields, reported no missing dependencies, and denied cross-tenant access both ways. Source binding and history preserved. No site, OAuth credentials, or tenant configuration included. The two fixture UUIDs are synthetic provenance, not live IDs or reusable authorization receipts. This is not a formal marketplace record; do not modify native checksum or rely on a simulated approval.
