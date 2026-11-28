// Copia web/dist a server/internal/webui/dist para embeberlo en el binario Go.
import { cpSync, existsSync, readdirSync, rmSync } from "node:fs";
import { join } from "node:path";

const src = "web/dist";
const dst = "server/internal/webui/dist";

if (!existsSync(join(src, "index.html"))) {
  console.error(`No existe ${src}/index.html: ejecuta antes "npm --prefix web run build".`);
  process.exit(1);
}
for (const entry of readdirSync(dst)) {
  if (entry !== ".gitkeep") rmSync(join(dst, entry), { recursive: true, force: true });
}
cpSync(src, dst, { recursive: true });
console.log(`Copiado ${src} -> ${dst}`);
