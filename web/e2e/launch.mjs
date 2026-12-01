// Launchers for the e2e stack, used by playwright.config.ts (webServer).
//   node e2e/launch.mjs mail  → Mailpit (no Docker) on E2E_SMTP_ADDR / E2E_MAILPIT_ADDR
//   node e2e/launch.mjs hub   → builds the Go server and serves it on E2E_HUB_ADDR with a
//                               fresh data dir in the OS temp dir (wiped on every run)
// The rest of the configuration comes from the environment set by Playwright.
// Never prints secrets.
import { spawn, spawnSync } from 'node:child_process'
import { createECDH, randomBytes } from 'node:crypto'
import { existsSync, mkdirSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const goOnWindows = 'C:\\Program Files\\Go\\bin\\go.exe'
const go = process.platform === 'win32' && existsSync(goOnWindows) ? goOnWindows : 'go'
const serverDir = join(import.meta.dirname, '..', '..', 'server')

function fail(message) {
  console.error(`[e2e] ${message}`)
  process.exit(1)
}

function required(name) {
  const value = process.env[name]
  if (!value) fail(`falta la variable ${name}`)
  return value
}

/** Runs the long-lived process, forwarding signals and its exit code. */
function serve(cmd, args, options = {}) {
  const child = spawn(cmd, args, { stdio: 'inherit', ...options })
  child.on('error', (err) => fail(`no se pudo arrancar ${cmd} (¿está Go instalado?): ${err.message}`))
  for (const signal of ['SIGINT', 'SIGTERM']) process.on(signal, () => child.kill(signal))
  child.on('exit', (code, signal) => process.exit(code ?? (signal ? 1 : 0)))
}

function mail() {
  serve(go, [
    'run',
    'github.com/axllent/mailpit@v1.33.1', // same version as `npm run mail` and compose.dev.yaml
    '--smtp', required('E2E_SMTP_ADDR'),
    '--listen', required('E2E_MAILPIT_ADDR'),
    '--smtp-auth-accept-any',
    '--smtp-auth-allow-insecure',
  ], { cwd: serverDir })
}

function hub() {
  const addr = required('E2E_HUB_ADDR')
  const dir = join(tmpdir(), 'home-hub-e2e')
  try {
    rmSync(dir, { recursive: true, force: true })
  } catch (err) {
    fail(`no se pudo borrar ${dir}; ¿queda un servidor e2e anterior en marcha? (${err.message})`)
  }
  // Not recursive: fails if someone recreated the dir between rm and mkdir.
  mkdirSync(dir)
  const bin = join(dir, process.platform === 'win32' ? 'hub.exe' : 'hub')
  const data = join(dir, 'pb_data')

  const build = spawnSync(go, ['build', '-o', bin, './cmd/hub'], { cwd: serverDir, stdio: 'inherit' })
  if (build.status !== 0) fail('go build falló')

  // A superuser with a random password nobody knows: without one, PocketBase's
  // first `serve` opens the browser on its installer and prints a setup token.
  // It is briefly visible in the local process list; acceptable for a throwaway
  // DB bound to 127.0.0.1.
  const password = randomBytes(24).toString('base64url')
  const su = spawnSync(bin, ['superuser', 'upsert', 'superuser@example.test', password, `--dir=${data}`], { stdio: 'ignore' })
  if (su.status !== 0) fail('no se pudo preparar la base de datos de e2e')

  // Throwaway VAPID keys (push on, E8) that live only in this process and the server's env.
  const ecdh = createECDH('prime256v1')
  ecdh.generateKeys()
  const env = {
    ...process.env,
    VAPID_PUBLIC_KEY: ecdh.getPublicKey().toString('base64url'),
    // 32 bytes: getPrivateKey() drops leading zero bytes.
    VAPID_PRIVATE_KEY: Buffer.from(ecdh.getPrivateKey('hex').padStart(64, '0'), 'hex').toString('base64url'),
    VAPID_SUBJECT: 'mailto:e2e@example.test',
  }
  serve(bin, ['serve', `--http=${addr}`, `--dir=${data}`], { env })
}

const commands = { mail, hub }
const command = commands[process.argv[2]]
if (!command) fail('uso: node e2e/launch.mjs <mail|hub>')
command()
