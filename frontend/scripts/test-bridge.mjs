import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { mkdtemp, rm } from 'node:fs/promises'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { fileURLToPath } from 'node:url'

const frontendDirectory = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const repository = resolve(frontendDirectory, '..')
const temporaryDirectory = await mkdtemp(join(tmpdir(), 'desktun-bridge-'))
const executable = join(temporaryDirectory, process.platform === 'win32' ? 'desktun-bridge.exe' : 'desktun-bridge')
let server
let serverOutput = ''

async function run(executablePath, args, cwd, environment = {}) {
  const child = spawn(executablePath, args, { cwd, env: { ...process.env, ...environment }, stdio: 'inherit', windowsHide: true })
  const [code] = await once(child, 'exit')
  if (code !== 0) throw new Error(`${executablePath} exited with ${code}`)
}

try {
  await run('go', ['build', '-trimpath', '-tags=production,server,purego,gtk3', '-ldflags=-s -w', '-o', executable, './cmd/desktun'], repository, { CGO_ENABLED: '0' })
  const reservation = createServer()
  reservation.listen(0, '127.0.0.1')
  await once(reservation, 'listening')
  const port = reservation.address().port
  await new Promise((resolve, reject) => reservation.close(error => error ? reject(error) : resolve()))
  const address = `http://127.0.0.1:${port}`
  server = spawn(executable, [], {
    cwd: repository,
    env: { ...process.env, DESKTUN_CONFIG_DIR: join(temporaryDirectory, 'config'), WAILS_SERVER_HOST: '127.0.0.1', WAILS_SERVER_PORT: String(port), FRONTEND_DEVSERVER_URL: 'http://127.0.0.1:1' },
    windowsHide: true,
    stdio: ['ignore', 'pipe', 'pipe'],
  })
  server.on('error', error => { serverOutput += error.stack })
  for (const stream of [server.stdout, server.stderr]) stream.on('data', data => { serverOutput = (serverOutput + data).slice(-16000) })
  let ready = false
  for (let attempt = 0; attempt < 120; attempt++) {
    if (!server.pid || server.exitCode !== null || server.signalCode !== null) throw new Error(`Wails bridge exited before readiness\n${serverOutput}`)
    try { ready = (await fetch(address, { signal: AbortSignal.timeout(500) })).ok } catch {}
    if (ready) break
    await delay(250)
  }
  if (!ready) throw new Error(`Wails bridge did not become ready\n${serverOutput}`)
  await run(process.execPath, [join(frontendDirectory, 'node_modules/@playwright/test/cli.js'), 'test'], frontendDirectory, { DESKTUN_NATIVE_SERVER: address })
} catch (error) {
  console.error(error, serverOutput)
  process.exitCode = 1
} finally {
  if (server?.pid && server.exitCode === null && server.signalCode === null) {
    const stopped = once(server, 'exit')
    server.kill()
    await stopped
  }
  await rm(temporaryDirectory, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 })
}
