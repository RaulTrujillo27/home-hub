// Fixed addresses of the throwaway e2e stack (see playwright.config.ts).
// Dedicated ports so it never clashes with `npm run dev` (8090/5173) or `npm run mail` (1025/8025).
export const WEB_URL = 'http://localhost:5174'
export const HUB_ADDR = '127.0.0.1:18090'
/** Fake assistant engine (llama.cpp-like), only reachable by the e2e hub. */
export const ASSISTANT_ADDR = '127.0.0.1:18091'
export const SMTP_ADDR = '127.0.0.1:11025'
export const MAILPIT_ADDR = '127.0.0.1:18025'
export const MAILPIT_URL = `http://${MAILPIT_ADDR}`

/** First platform admin, created at boot from HUB_ADMIN_EMAIL. */
export const ADMIN_EMAIL = 'admin@example.test'
