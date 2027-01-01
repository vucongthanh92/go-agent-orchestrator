#!/bin/sh
set -eu

: "${GAO_AGY_ARM64_ARCHIVE:?Set the path to the pinned Antigravity 1.6.7 Linux ARM64 archive}"
: "${GAO_ACP_NODE_IMAGE:?Set the local Linux ARM64 Node image ID}"
case "$GAO_ACP_NODE_IMAGE" in sha256:*) ;; *) exit 2 ;; esac
[ "$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$GAO_ACP_NODE_IMAGE")" = linux/arm64 ]

expected=07912ba513449f8804faf28dccf258482a104121f1c661f517f61dba1518533abcccef3451ef7b0463648a7260745ef2f088964a1c2de82d9727aacbab57eddd
actual=$(shasum -a 512 "$GAO_AGY_ARM64_ARCHIVE")
[ "${actual%% *}" = "$expected" ] || { echo "Antigravity archive SHA-512 mismatch" >&2; exit 2; }

scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
chmod 755 "$scratch"
tar -xOzf "$GAO_AGY_ARM64_ARCHIVE" antigravity >"$scratch/agy"
chmod 555 "$scratch/agy"

docker run --rm --pull=never --platform linux/arm64 --network none --read-only --init \
  --user 10001:10001 --cap-drop ALL --security-opt no-new-privileges \
  --cpus 1 --memory 512m --pids-limit 64 \
  --tmpfs /tmp:rw,nosuid,nodev,noexec,mode=1777,size=32m \
  --mount "type=bind,src=$scratch,dst=/fixture,readonly" \
  --entrypoint node -i "$GAO_ACP_NODE_IMAGE" - <<'JS'
const { spawn, execFileSync } = require('node:child_process')
const { mkdtempSync } = require('node:fs')
const binary = '/fixture/agy'
const home = mkdtempSync('/tmp/gao-agy-')
const options = {
  cwd: home,
  env: { HOME: home, PATH: '/usr/local/bin:/usr/bin:/bin', TMPDIR: '/tmp' },
}
const version = execFileSync(binary, ['--version'], {
  ...options, encoding: 'utf8', timeout: 5000, maxBuffer: 8192,
}).trim()
if (!/^1\.6\.7(?:\s|$)/.test(version)) throw Error('unexpected Antigravity version')

const child = spawn(binary, ['acp'], { ...options, stdio: ['pipe', 'pipe', 'ignore'] })
let output = ''
let failure
let reply
function reject(message) {
  failure ||= message
  child.kill('SIGKILL')
}
const timer = setTimeout(() => reject('ACP initialize or EOF shutdown timed out'), 15000)
child.stdout.setEncoding('utf8').on('data', (data) => {
  output += data
  if (output.length > 65536) return reject('oversized ACP output')
  const end = output.indexOf('\n')
  if (end < 0) return
  let event
  try {
    event = JSON.parse(output.slice(0, end))
  } catch {
    return reject('invalid ACP JSON-RPC frame')
  }
  output = output.slice(end + 1)
  if (reply || event.jsonrpc !== '2.0' || event.id !== 1 ||
      event.error || event.result?.protocolVersion !== 1) {
    return reject('unexpected ACP initialize response')
  }
  reply = event.result
  child.stdin.end()
})
child.on('error', () => reject('ACP process unavailable'))
child.stdin.on('error', () => reject('ACP stdin closed before handshake'))
child.on('close', (code) => {
  clearTimeout(timer)
  if (failure || code !== 0 || !reply || output.trim()) {
    console.error(failure || ('ACP process did not exit cleanly: ' + code))
    process.exitCode = 1
    return
  }
  console.log(JSON.stringify({
    binaryVersion: version,
    protocolVersion: reply.protocolVersion,
    declaredCapabilities: reply.agentCapabilities,
    declaredAuthMethodIds: (reply.authMethods || []).map((method) => method.id),
    cleanExit: true,
  }))
})
child.stdin.write(JSON.stringify({
  jsonrpc: '2.0', id: 1, method: 'initialize',
  params: { protocolVersion: 1, clientCapabilities: {},
            clientInfo: { name: 'gao-offline-probe', version: '1' } },
}) + '\n')
JS
