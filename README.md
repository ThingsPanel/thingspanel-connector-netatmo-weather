# ThingsPanel Netatmo Weather — source-only BLOCKED candidate

**Do not install or publish this candidate.** Runtime entrypoint deliberately exits nonzero. Stock ThingsPanel CE has no secure authenticated tenant-specific credential path for Netatmo. Do not put access tokens, refresh tokens or OAuth client secrets into service-access vouchers, URLs, device configuration or shared plugin environment. The previous candidate's proposed voucher access-token path is withdrawn; SDK callbacks decline discovery and binding and no runtime telemetry is emitted.

This Apache-2.0 candidate preserves only independently tested transport for owner-authorized indoor Netatmo Weather Station (NAMain). Official [Netatmo Connect](https://dev.netatmo.com/) describes OAuth authorization-code grants with device scopes. [Authentication](https://dev.netatmo.com/apidocumentation/oauth) and [weather API](https://dev.netatmo.com/apidocumentation/weather) require legitimate app and owner consent. A short-lived access token is still a bearer secret. No supported stock tenant-scoped confidential access-token provisioning or renewal was verified; no vendor credentials or real account used.

Future required conditions:
- Owner app registration/consent, read_station scope, vendor terms/quota and precise endpoint schema verified.
- Tenant-scoped encrypted secret provisioning and authenticated runtime access; no plaintext voucher fallback, no shared install-level secret. See backend review-only PR #324 (not merged).
- Durable OAuth access+refresh rotation, serialized claim and atomic replacement, reauthorization on ambiguous discarded provider response.
- Re-enable callbacks only when these controls are integrated and tested; real stock platform and actual authorized vendor account acceptance plus signed immutable images before publication.

Transport behavior (synthetic fixtures only): fixed official HTTPS endpoint, exact owner-selected station MAC, rejects favorites/guest/unreachable/invalid or stale records; reads validated temperature, humidity, CO2, pressure and noise, no controls or location. Vendor sample shape cross-checked MIT pyatmo pinned 211a627a8ed1500a99e8c801555228c103b16056. Existing Dockerfile and catalog are non-installable release-development material, not approved image. Do not build or publish blocked runtime as usable plugin.
