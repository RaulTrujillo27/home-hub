// Launchers for the e2e stack, used by playwright.config.ts (webServer).
//   node e2e/launch.mjs mail  → Mailpit (no Docker) on E2E_SMTP_ADDR / E2E_MAILPIT_ADDR
//   node e2e/launch.mjs hub   → builds the Go server and serves it on E2E_HUB_ADDR with a
//                               fresh data dir in the OS temp dir (wiped on every run), plus a
//                               fake assistant engine on E2E_ASSISTANT_ADDR (HUB_ASSISTANT_URL)
// The rest of the configuration comes from the environment set by Playwright.
// Never prints secrets.
import { spawn, spawnSync } from 'node:child_process'
import { createECDH, randomBytes } from 'node:crypto'
import { createServer } from 'node:http'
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

/**
 * The assistant's model answer for a sentence (the closed JSON schema of
 * server/internal/modules/assistant/prompt/schema.json): deterministic, the
 * server still validates and resolves it (dates, people, said times).
 */
function fakeModelAnswer(sentence) {
  if (!/dentista/i.test(sentence)) return { items: [], not_understood: [] }
  return {
    items: [
      { kind: 'shopping', name: 'Leche' },
      { kind: 'event', title: 'Dentista', when: { day: 'martes', time: '17:00' } },
      { kind: 'chore', title: 'Sacar la basura', repeat: { every: 'week', weekdays: ['jueves'] }, people: ['Luis'] },
    ],
    not_understood: [],
  }
}

/**
 * A minimal llama.cpp server for e2e (what engine.go calls): /health and an
 * OpenAI-like /v1/chat/completions. Never logs the request (the sentence).
 */
function fakeEngine(addr) {
  const [host, port] = addr.split(':')
  const server = createServer((req, res) => {
    const chunks = []
    let size = 0
    req.on('data', (c) => {
      size += c.length
      if (size <= 64 * 1024) chunks.push(c)
    })
    req.on('end', () => {
      const send = (status, body) => {
        res.writeHead(status, { 'Content-Type': 'application/json' })
        res.end(JSON.stringify(body))
      }
      if (req.method === 'GET' && req.url === '/health') return send(200, { status: 'ok' })
      if (req.method !== 'POST' || req.url !== '/v1/chat/completions') return send(404, { error: 'not found' })
      let sentence = ''
      try {
        const body = JSON.parse(Buffer.concat(chunks).toString('utf8'))
        sentence = String(body.messages?.find((m) => m.role === 'user')?.content ?? '')
      } catch {
        return send(400, { error: 'bad request' })
      }
      send(200, { choices: [{ message: { role: 'assistant', content: JSON.stringify(fakeModelAnswer(sentence)) } }] })
    })
  })
  server.on('error', (err) => fail(`no se pudo arrancar el motor falso del asistente en ${addr}: ${err.message}`))
  server.listen(Number(port), host)
  return `http://${addr}`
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
    HUB_ASSISTANT_URL: fakeEngine(required('E2E_ASSISTANT_ADDR')),
  }
  serve(bin, ['serve', `--http=${addr}`, `--dir=${data}`], { env })
}

const commands = { mail, hub }
const command = commands[process.argv[2]]
if (!command) fail('uso: node e2e/launch.mjs <mail|hub>')
command()
