// Dev launcher for the Go server. Run through `node --env-file-if-exists=.env`
// so the variables in .env reach the server (real environment variables win).
// Never prints the values.
import { spawn } from "node:child_process";
import { existsSync } from "node:fs";
import { join } from "node:path";

const goOnWindows = join("C:\\Program Files", "Go", "bin", "go.exe");
const go = process.platform === "win32" && existsSync(goOnWindows) ? goOnWindows : "go";

const child = spawn(go, ["run", "./cmd/hub", "serve", "--http=127.0.0.1:8090"], {
  cwd: join(import.meta.dirname, "..", "server"),
  stdio: "inherit",
});
child.on("error", (err) => {
  console.error(`No se pudo arrancar el servidor (¿está Go instalado?): ${err.message}`);
  process.exit(1);
});
for (const signal of ["SIGINT", "SIGTERM"]) {
  process.on(signal, () => child.kill(signal));
}
child.on("exit", (code, signal) => process.exit(code ?? (signal ? 1 : 0)));
