#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
# Do not run on a workstation. This job uses a disposable GitHub-hosted runner.
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_OS:-}" == Linux && "${RUNNER_ARCH:-}" == X64 ]]
[[ "$(id -u)" == 0 ]]
[[ "$TP819_PROJECT" =~ ^tp819-ci-[0-9]+-[0-9]+$ ]]
[[ "$TP819_LAB_DIR" == "$RUNNER_TEMP/$TP819_PROJECT/stack" && "$TP819_EVIDENCE" == "$RUNNER_TEMP/$TP819_PROJECT/evidence" ]]
REPO=$(pwd -P)
CI="$REPO/ci/v1410"
BASE=$(dirname "$TP819_LAB_DIR")
[[ "${TP819_COMMAND_CONTROL_GATE:-0}" == 1 ]]
mkdir -m 700 -p "$TP819_LAB_DIR" "$TP819_EVIDENCE" "$BASE/private"
# Only fixed stage statements and validated identifiers reach the uploaded artifact.
E="$TP819_EVIDENCE/acceptance.txt"
: > "$E"
STAGE=initialization
note(){ printf '%s\n' "$*" | tee -a "$E"; }
step(){ STAGE="$1"; shift; note "START $STAGE"; "$@" > "$BASE/private/$STAGE.log" 2>&1; note "PASS $STAGE"; }
finish(){
  rc=$?; set +e
  if ((rc)); then note "FAIL $STAGE exit=$rc (private logs withheld; no later acceptance gates claimed)"; fi
  if [[ -f "$TP819_LAB_DIR/docker-compose.yml" && -f "$TP819_LAB_DIR/.env" ]]; then
    if [[ "$STAGE" == start-official-stack ]]; then
      (cd "$TP819_LAB_DIR" && python3 - <<'PYDIAG'
import subprocess,re
# Classify only fixed error categories. Do not echo log lines or payloads.
for service in ('broker-owner','notification-core','notification-smtp','notification-gateway','encore-api','backend','mosquitto','thingsvis-studio'):
 p=subprocess.run(['docker','compose','logs','--no-color','--tail','100',service],stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,text=True,timeout=12)
 for category,pattern in [('file-permission-denied',r'permission denied|operation not permitted'),('file-missing',r'no such file or directory'),('db-auth-failure',r'password authentication failed'),('connection-refused',r'connection refused'),('tls-error',r'x509:|tls:'),('dictionary-config-invalid',r'dictionary configuration is invalid'),('dictionary-schema',r'dictionary schema adoption is not ready'),('auth-privacy',r'auth_privacy_profile_invalid'),('auth-config',r'auth_config_file_unavailable|auth_config_json_invalid'),('auth-origin',r'auth_session_or_origin_config_invalid'),('service-init',r'failed to initialize service|unable to initialize service'),('runtime-config',r'missing .*database|database.*not configured|invalid infra config')]:
  if re.search(pattern,p.stdout,re.I): print(f'DIAG {service} {category}')
PYDIAG
      ) 2>/dev/null >> "$E" || true
    fi
    (cd "$TP819_LAB_DIR" && docker compose ps --format '{{.Service}} {{.State}} {{.Health}}') 2>/dev/null >> "$E"
  fi
  # Runner is ephemeral; stopping only this uniquely named disposable stack.
  if [[ -f "$TP819_LAB_DIR/tools/scope_sync.py" ]]; then
    python3 "$TP819_LAB_DIR/tools/scope_sync.py" stop --state-dir "$TP819_LAB_DIR/.tp-agent" >/dev/null 2>&1 || true
  fi
  docker rm -f "$TP819_PROJECT-market" "$TP819_PROJECT-simulator" > /dev/null 2>&1 || true
  docker rm -f "tp-agent-$TP819_PROJECT" > /dev/null 2>&1 || true
  if [[ -f "$TP819_LAB_DIR/docker-compose.yml" && -f "$TP819_LAB_DIR/.env" ]]; then
    (cd "$TP819_LAB_DIR" && docker compose down --volumes --remove-orphans) > /dev/null 2>&1 || true
  fi
  rm -rf -- "$BASE/private" "$TP819_LAB_DIR"
  exit "$rc"
}
trap finish EXIT
note "Netatmo real platform acceptance: Linux x86_64 GitHub-hosted Docker Engine, no registry/market publication, synthetic fixtures only"
# A separate manual workflow fixes the published image to a previously verified
# public index. Default source acceptance remains unchanged.
note 'Exact checked-out Netatmo candidate + reviewed backend native authorization and simulated weather'
note "installer v1.4.10 commit a2c8b50b8caea78b704056494ee2a0445151c03b (frontend 1.4.10; backend/encore/broker 1.4.9)"
# codeload gzip bytes can differ across regions; verify the actual immutable Git
# object and release tag, then archive just the verified tree.
STAGE=release-source
git init -q "$BASE/private/installer-source"
git -C "$BASE/private/installer-source" remote add origin https://github.com/ThingsPanel/thingspanel-installer.git
step fetch-official-release git -C "$BASE/private/installer-source" fetch --depth=1 origin refs/tags/v1.4.10
STAGE=release-commit
actual=$(git -C "$BASE/private/installer-source" rev-parse 'FETCH_HEAD^{commit}')
[[ "$actual" == 'a2c8b50b8caea78b704056494ee2a0445151c03b' ]]
git -C "$BASE/private/installer-source" archive --format=tar "$actual" | tar -xf - -C "$TP819_LAB_DIR"
note "PASS pinned release tag/commit $actual"
cd "$TP819_LAB_DIR"
step prepare-isolated-stack python3 "$CI/prepare_stack.py" "$PWD"
step native-prepare python3 config/native/prepare.py
# Rendered Compose includes credentials, never write it into evidence.
STAGE=compose-isolation
python3 - <<'PY' > "$BASE/private/compose-isolation.log" 2>&1
import json,subprocess
x=json.loads(subprocess.check_output(['docker','compose','config','--format','json']))
assert not x['services']['postgres'].get('ports') and not x['services']['redis'].get('ports')
for service in x['services'].values():
 for p in service.get('ports',[]): assert p.get('host_ip')=='127.0.0.1'
assert x['networks']['thingspanel_network']['ipam']['config'][0]['subnet']=='172.31.219.0/24'
PY
note 'PASS Compose isolation (loopback only; private DB/Redis/network)'
STAGE=native-private-file-ownership
python3 - <<'PYOWN' > "$BASE/private/native-private-file-ownership.log" 2>&1
import pathlib, stat
root=pathlib.Path('config/native')
b=root/'broker'
s=b.stat()
assert s.st_uid==0 and s.st_gid==1883 and stat.S_IMODE(s.st_mode)==0o750
for name in ('owner.pem','plugin-token','services.json','owner-tokens.json'):
 s=(b/name).stat()
 assert (s.st_uid,s.st_gid,stat.S_IMODE(s.st_mode))==(1883,1883,0o440), name
for p in [*root.glob('notification-*.pem'),root/'internal.key']:
 s=p.stat()
 assert s.st_uid==0 and stat.S_IMODE(s.st_mode)==0o600,p.name
PYOWN
note 'PASS native Linux private file ownership (broker 1883:1883; root-only notification identities)'
# Registry pulls are external, transient failures occurred before any test.
# Retry only the original immutable Compose image references, never substitute
# an image or tag. Emit only fixed classes, not registry logs/auth details.
STAGE=pull-official-images
note "START $STAGE"
pull_rc=1
for attempt in 1 2 3; do
  if docker compose pull > "$BASE/private/pull-official-images.log" 2>&1; then
    pull_rc=0; break
  else
    pull_rc=$?
  fi
  python3 - "$BASE/private/pull-official-images.log" "$attempt" <<'PYREG' >> "$E"
import pathlib,re,sys
log=pathlib.Path(sys.argv[1]).read_text(errors='replace')
classes={'network-timeout':r'i/o timeout|context deadline exceeded|connection reset|temporary failure|TLS handshake timeout|unexpected EOF','registry-throttled':r'too many requests|rate limit|429','registry-unavailable':r'502|503|504|service unavailable|gateway timeout','auth-denied':r'unauthorized|denied|authentication required','missing-image':r'manifest unknown|not found','disk-capacity':r'no space left on device'}
found=[k for k,v in classes.items() if re.search(v,log,re.I)]
print('DIAG registry pull attempt',sys.argv[2],','.join(found) or 'unclassified')
PYREG
  if ((attempt<3)); then sleep "$((attempt*15))"; fi
done
((pull_rc==0)) || exit "$pull_rc"
note "PASS $STAGE"
if [[ "${TP819_COMMAND_CONTROL_GATE:-0}" == 1 ]]; then
  STAGE=candidate-backend-image
  [[ "${TP819_CANDIDATE_BACKEND_IMAGE:-}" == "$TP819_PROJECT-backend:owner" ]]
  docker image inspect "$TP819_CANDIDATE_BACKEND_IMAGE" >/dev/null
  # Replace the backend service only; all other services use the pinned official images.
  python3 - "$TP819_CANDIDATE_BACKEND_IMAGE" <<'PYCAND'
import pathlib,sys
p=pathlib.Path('docker-compose.yml'); s=p.read_text()
old='  backend:\n    image: ${TP_BACKEND_IMAGE:-registry.cn-hangzhou.aliyuncs.com/thingspanel/thingspanel-go@sha256:eb1409e8804845420f634a74c314ffc6debd580e52c19d4e6ce8cb8d8e7b0281}'
assert s.count(old)==1
p.write_text(s.replace(old,'  backend:\n    image: '+sys.argv[1],1))
PYCAND
  note 'PASS candidate backend image selected (not a stock CE control test)'
fi
if [[ -n "${TP819_NATIVE_AUTH_IMAGE:-}" ]]; then
  STAGE=native-auth-owner-profile
  set +e
  python3 "$CI/native_auth_profile.py" "$TP819_NATIVE_AUTH_IMAGE" > "$BASE/private/native-auth-owner-profile.log" 2>&1
  rc=$?
  set -e
  python3 - "$BASE/private/native-auth-owner-profile.log" <<'PYDIAG' >> "$E"
import pathlib,re,sys
for line in pathlib.Path(sys.argv[1]).read_text(errors='replace').splitlines():
 m=re.fullmatch(r'  File "[^"\n]*/native_auth_profile\.py", line ([0-9]+), in <module>',line)
 if m: print('Native auth fixture line',m.group(1))
 elif re.fullmatch(r'[a-zA-Z_][a-zA-Z0-9_.]*(?:Error|Exception)(?::.*)?',line):print('Native auth exception',line.split(':',1)[0])
PYDIAG
  if ((rc)); then exit "$rc"; fi
  note 'PASS native-auth-owner-profile'
fi
step native-bootstrap python3 config/native/prepare.py --bootstrap
if [[ -n "${TP819_NATIVE_AUTH_IMAGE:-}" ]]; then
  step native-profile-after-bootstrap python3 "$CI/native_auth_post_bootstrap.py"
  step netatmo-gateway python3 "$CI/netatmo_gateway.py"
fi
# The existing device reservation component belongs to backend startup,
# unlike the installer bootstrap SQL groups. Check only after actual service health.
step start-official-stack docker compose up -d --pull never --wait --wait-timeout 360
STAGE=owner-schema-after-start
docker compose exec -T postgres psql -U postgres -d ThingsPanel -Atqc "SELECT to_regclass('public.device_id_reservations') IS NOT NULL" | grep -qx t
note 'PASS native device identity schema after actual backend startup'
step verify-official-platform python3 config/native/prepare.py --verify
STAGE=platform-version
python3 - <<'PY' > "$BASE/private/platform-version.log" 2>&1
import json,urllib.request
p='http://127.0.0.1:58140'
op=urllib.request.build_opener(urllib.request.ProxyHandler({}))
with op.open(p+'/api/v1/sys_version',timeout=15) as r: v=json.load(r)
assert v.get('data',v).get('version')=='v1.4.9-owner'
with op.open(p+'/automation-core/v1/health',timeout=15) as r: h=json.load(r)
assert h['status']=='ok' and h['database']=='ok'
PY
note 'PASS actual platform Web/native APIs, scheduler, notification authentication, candidate backend API v1.4.9-owner'
# Validate the exact official AMD64 Agent binary against the signed release catalog, not a patched candidate.
mkdir -m 700 "$BASE/private/trust" "$BASE/private/catalog"
STAGE=official-agent-verification
python3 - <<'PY' > "$BASE/private/trust-material.log" 2>&1
import pathlib,sys
sys.path.insert(0,str(pathlib.Path('config/native').resolve()))
import update
p=pathlib.Path('../private/trust/official.pem').resolve(); p.write_bytes(update.PLUGIN_TRUST_PEM)
PY
OFFICIAL_CATALOG="$PWD/plugins/connectors/catalog-linux-amd64.json"
step official-signed-catalog python3 tools/plugin_catalog.py verify --trust-root "$BASE/private/trust/official.pem" --catalog "$OFFICIAL_CATALOG"
STAGE=official-catalog-pin
python3 - "$OFFICIAL_CATALOG" <<'PY' > "$BASE/private/catalog-pin.log" 2>&1
import json,sys
c=json.load(open(sys.argv[1])); assert c['release_tag']=='plugin-connectors-v1.0.2' and c['target_platform']=='linux/amd64'
assert c['agent_sha256']=='baf9c6f92c012e97fe4797d029ffd16b3484ccbbcb097ff580699ccd08473656'
PY
step official-agent-download curl --proto '=https' --tlsv1.2 -fLsS --retry 3 --max-time 180 'https://github.com/ThingsPanel/thingspanel-installer/releases/download/plugin-connectors-v1.0.2/tp-agent-linux-amd64' -o "$BASE/private/tp-agent-linux-amd64"
STAGE=official-agent-checksum
printf '%s  %s\n' 'baf9c6f92c012e97fe4797d029ffd16b3484ccbbcb097ff580699ccd08473656' "$BASE/private/tp-agent-linux-amd64" | sha256sum -c --status
chmod 700 "$BASE/private/tp-agent-linux-amd64"
note 'PASS official unmodified linux/amd64 Agent SHA256 baf9c6f92c012e97fe4797d029ffd16b3484ccbbcb097ff580699ccd08473656 (release plugin-connectors-v1.0.2; architecture-specific binary, no embedded VCS revision)'
# Locally build exact checked-out source on the ephemeral runner; no push.
step build-candidate-image docker build --platform linux/amd64 -t "$TP819_PROJECT-netatmo" "$REPO"
IMAGE=$(docker image inspect "$TP819_PROJECT-netatmo" --format '{{.Id}}')
note "PASS candidate image $IMAGE"
STAGE=image-policy
[[ "$IMAGE" =~ ^sha256:[0-9a-f]{64}$ ]]
python3 - "$IMAGE" <<'PY' > "$BASE/private/image-policy.log" 2>&1
import json,subprocess,sys
x=json.loads(subprocess.check_output(['docker','image','inspect',sys.argv[1]]))[0]; assert x['Os']=='linux' and x['Architecture']=='amd64'
c=x['Config']; assert not c.get('Labels') and not c.get('Volumes') and not c.get('OnBuild')
PY
note "PASS image $IMAGE linux/amd64; no labels/volumes/onbuild"
# Signed operator catalog with a unique key for this disposable runner only.
step lab-signing-key openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out "$BASE/private/trust/lab-only-key.pem"
step lab-public-root openssl pkey -in "$BASE/private/trust/lab-only-key.pem" -pubout -out "$BASE/private/trust/lab-only-root.pem"
python3 - "$REPO/plugin-catalog-entry.example.json" "$BASE/private/catalog-entry.json" "$IMAGE" <<'PY'
import json,sys
p=json.load(open(sys.argv[1])); assert p['id']=='netatmo-weather'; p['image_id']=sys.argv[3]; p['image_platform']='linux/amd64'; p['platform']['network_alias']='netatmo-weather'; p['env']=[x for x in p['env'] if not x.startswith('NETATMO_NATIVE_BROKER_REVIEW=')]+['NETATMO_NATIVE_BROKER_REVIEW=true','SERVICE_SYNC_INTERVAL=10s','NETATMO_ISOLATED_DIAGNOSTIC=true']; json.dump(p,open(sys.argv[2],'w'))
PY
step lab-sign-catalog python3 tools/plugin_catalog.py publish --key "$BASE/private/trust/lab-only-key.pem" --out "$BASE/private/catalog" --version "$TP819_PROJECT" --plugin-file "$BASE/private/catalog-entry.json"
step lab-verify-catalog python3 tools/plugin_catalog.py verify --trust-root "$BASE/private/trust/lab-only-root.pem" --catalog "$BASE/private/catalog/plugin-catalog.json"
# Isolated CA trust only in the candidate backend on this ephemeral runner.
STAGE=synthetic-vendor
mkdir -m 700 "$BASE/private/vendor"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -keyout "$BASE/private/vendor/ca.key" -out "$BASE/private/vendor/ca.crt" -subj '/CN=Netatmo isolated review CA' >/dev/null 2>&1
openssl req -newkey rsa:2048 -nodes -keyout "$BASE/private/vendor/vendor.key" -out "$BASE/private/vendor/vendor.csr" -subj '/CN=api.netatmo.com' >/dev/null 2>&1
printf 'subjectAltName=DNS:api.netatmo.com\nextendedKeyUsage=serverAuth\n' > "$BASE/private/vendor/ext"
openssl x509 -req -in "$BASE/private/vendor/vendor.csr" -CA "$BASE/private/vendor/ca.crt" -CAkey "$BASE/private/vendor/ca.key" -CAcreateserial -out "$BASE/private/vendor/vendor.crt" -days 1 -extfile "$BASE/private/vendor/ext" >/dev/null 2>&1
cp "$BASE/private/vendor/ca.crt" config/native/netatmo-vendor-ca.crt
chmod 644 config/native/netatmo-vendor-ca.crt
step start-simulator docker run -d --name "$TP819_PROJECT-simulator" --network "${TP819_PROJECT}_thingspanel_network" --ip 172.31.219.240 --read-only --cap-drop ALL --security-opt no-new-privileges --sysctl net.ipv4.ip_unprivileged_port_start=0 --mount "type=bind,source=$BASE/private/vendor/vendor.crt,target=/fixture/vendor.crt,readonly" --mount "type=bind,source=$BASE/private/vendor/vendor.key,target=/fixture/vendor.key,readonly" --mount "type=bind,source=$CI/vendor_fixture.py,target=/app.py,readonly" python:3.12-alpine python /app.py
step start-official-agent python3 tools/agent_host.py up --stack-dir "$PWD" --agent-dir "$PWD/.tp-agent" --agent-bin "$BASE/private/tp-agent-linux-amd64" --catalog "$BASE/private/catalog/plugin-catalog.json" --trust-root "$BASE/private/trust/lab-only-root.pem" --agent-image 'registry.cn-hangzhou.aliyuncs.com/thingspanel/thingspanel-go@sha256:eb1409e8804845420f634a74c314ffc6debd580e52c19d4e6ce8cb8d8e7b0281' --network "${TP819_PROJECT}_thingspanel_network" --defer-scope-watcher
STAGE=actual-install
# Capture only fixed, non-secret install fields even on a failing activation.
set +e
python3 "$CI/lab_install_netatmo.py" > "$BASE/private/install.log" 2>&1
install_rc=$?
set -e
grep -E "^Netatmo install (enabled|installing|failed|disabled|error)( [a-zA-Z0-9_.:-]+)?$" "$BASE/private/install.log" >> "$E" || true
if ((install_rc)); then exit "$install_rc"; fi
note 'PASS official API install state enabled; not merely a health probe'
step running-exact-candidate-image python3 "$CI/verify_running_image.py" "$IMAGE"
note "PASS official Agent activated container uses exact candidate image config $IMAGE"
# Exact authorized tenant creates the native access first (pilot is initially off).
step protected-owner-policy python3 "$CI/netatmo_profile.py"
step start-market-fixture docker run -d --name "$TP819_PROJECT-market" --network "${TP819_PROJECT}_thingspanel_network" --ip 172.31.219.241 --network-alias netatmo-market -p 127.0.0.1:58189:8081 --mount "type=bind,source=$CI/template_market_fixture.py,target=/app.py,readonly" --read-only --cap-drop ALL --security-opt no-new-privileges python:3.12-alpine python /app.py
step restart-backend-with-review docker compose up -d --pull never --wait --wait-timeout 180 backend
step verify-market-fixture-config docker compose exec -T backend sh -ec 'test "$GOTP_MARKET_BASE_URL" = http://netatmo-market:8081'

# Gateway's backend upstream caches container address on startup: re-create frontend to resolve it.
step refresh-gateway docker compose restart frontend
STAGE=private-migration
docker compose exec -T postgres psql -U postgres -d ThingsPanel -Atqc "SELECT to_regclass('public.service_access_netatmo_binding') IS NOT NULL" | grep -qx t
note 'PASS review migration on actual candidate platform database'
# Verify an uninterrupted actual connector through the original host scope watcher.
# It must not need a manual restart or changed provider polling interval.
step snapshot-live-agent-connector python3 "$CI/connector_lifetime.py" record "$IMAGE"
step start-official-scope-watcher python3 tools/scope_sync.py ensure --stack-dir "$PWD" --state-dir "$PWD/.tp-agent"

STAGE=real-native-connect-import
set +e
python3 "$CI/netatmo_acceptance.py" import > "$BASE/private/import.log" 2>&1
rc=$?
set -e
grep '^PASS actual native' "$BASE/private/import.log" >> "$E" || true
python3 "$CI/diagnostics.py" "$BASE/private/import.log" >> "$E"
if ((rc)); then exit "$rc"; fi
# Do not force a scope refresh, restart or alter the production poll budget.
# The stock watcher must admit this newly imported tenant device itself.
# The actual first or next 15-minute poll must reach original platform storage.
STAGE=actual-mqtt-current-history
set +e
python3 "$CI/netatmo_acceptance.py" readback > "$BASE/private/readback.log" 2>&1
rc=$?
set -e
grep '^PASS actual\|^PASS original' "$BASE/private/readback.log" >> "$E" || true
python3 "$CI/diagnostics.py" "$BASE/private/readback.log" >> "$E"
if ((rc)); then
  python3 "$CI/telemetry_diagnostics.py" >> "$E" 2> "$BASE/private/telemetry-diagnostics.log" || note 'DIAG telemetry classification unavailable'
  exit "$rc"
fi
step unchanged-agent-connector-lifetime python3 "$CI/connector_lifetime.py" verify "$IMAGE"
note 'PASS actual same original Agent process through automatic scope refresh and reconnect, no manual restart'
note 'PASS complete candidate native Netatmo chain, synthetic vendor only; no production publish'
