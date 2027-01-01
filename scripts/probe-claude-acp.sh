#!/bin/sh
set -eu

# Supply a directory provisioned offline for the probe with the pinned npm package.
: "${GAO_CLAUDE_ACP_FIXTURE_DIR:?Set the absolute path to the prepared fixture directory}"
: "${GAO_CLAUDE_ACP_NODE_IMAGE:?Set the pinned Linux ARM64 Node image ID}"
case "$GAO_CLAUDE_ACP_FIXTURE_DIR" in /*) ;; *) exit 2 ;; esac
case "$GAO_CLAUDE_ACP_NODE_IMAGE" in sha256:*) ;; *) exit 2 ;; esac
[ "$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$GAO_CLAUDE_ACP_NODE_IMAGE")" = linux/arm64 ]

docker run --rm --pull=never --platform linux/arm64 --network none --read-only --init \
  --user 10001:10001 --cap-drop ALL --security-opt no-new-privileges \
  --cpus 1 --memory 512m --pids-limit 64 \
  --tmpfs /tmp:rw,nosuid,nodev,noexec,mode=1777,size=32m \
  --mount "type=bind,src=$GAO_CLAUDE_ACP_FIXTURE_DIR,dst=/fixture,readonly" \
  --entrypoint node -i "$GAO_CLAUDE_ACP_NODE_IMAGE" - <<'JS'
const { spawn } = require('node:child_process')
const { mkdtempSync, readFileSync } = require('node:fs')
const root = '/fixture/node_modules/@agentclientprotocol/claude-agent-acp'
const artifact = JSON.parse(readFileSync(root + '/package.json', 'utf8'))
if (artifact.version !== '0.120.1') throw Error('unexpected bridge version')
const home = mkdtempSync('/tmp/gao-acp-')
const child = spawn(process.execPath, [root + '/dist/index.js'], {
  cwd: home,
  env: { HOME: home, PATH: '/usr/local/bin:/usr/bin:/bin', TMPDIR: '/tmp' },
  stdio: ['pipe', 'pipe', 'ignore'],
})
let buffer = ''
let reply
let failure
function reject(message) {
  failure = message
  child.kill('SIGKILL')
}
const timer = setTimeout(() => reject('initialize or shutdown timed out'), 15000)
child.stdout.setEncoding('utf8').on('data', (chunk) => {
  buffer += chunk
  if (buffer.length > 65536) return reject('oversized ACP output')
  const newline = buffer.indexOf('\n')
  if (newline < 0) return
  let event
  try {
    event = JSON.parse(buffer.slice(0, newline))
  } catch {
    return reject('malformed ACP response')
  }
  buffer = buffer.slice(newline + 1)
  if (reply || event.jsonrpc !== '2.0' || event.id !== 1 ||
      event.error || event.result?.protocolVersion !== 1) {
    return reject('unexpected initialize response')
  }
  reply = event.result
  child.stdin.end()
})
child.on('error', () => reject('bridge process unavailable'))
child.on('close', (code) => {
  clearTimeout(timer)
  if (failure || code !== 0 || !reply || buffer.trim()) {
    console.error(failure || ('bridge did not exit cleanly: ' + code))
    process.exitCode = 1
    return
  }
  console.log(JSON.stringify({
    bridgeVersion: artifact.version,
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
