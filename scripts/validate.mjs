// Gate completo: lo mismo que ejecuta la CI. Funciona en PowerShell y en Linux.
import { spawnSync } from "node:child_process";

const steps = [
  { name: "gofmt", cmd: "gofmt", args: ["-l", "."], cwd: "server", failOnOutput: true },
  { name: "go vet", cmd: "go", args: ["vet", "./..."], cwd: "server" },
  { name: "go test", cmd: "go", args: ["test", "./..."], cwd: "server" },
  { name: "web lint", cmd: "npm", args: ["run", "lint"], cwd: "web" },
  { name: "web typecheck", cmd: "npm", args: ["run", "typecheck"], cwd: "web" },
  { name: "web test", cmd: "npm", args: ["run", "test"], cwd: "web" },
  { name: "web build", cmd: "npm", args: ["run", "build"], cwd: "web" },
];

const failed = [];
for (const s of steps) {
  console.log(`\n▶ ${s.name}`);
  const r = spawnSync(s.cmd, s.args, {
    cwd: s.cwd,
    shell: process.platform === "win32",
    encoding: "utf8",
    stdio: s.failOnOutput ? ["inherit", "pipe", "inherit"] : "inherit",
  });
  let ok = r.status === 0;
  if (s.failOnOutput) {
    const out = (r.stdout ?? "").trim();
    if (out) {
      console.log(`Ficheros sin formatear (ejecuta "gofmt -w ."):\n${out}`);
      ok = false;
    }
  }
  if (r.error) console.error(r.error.message);
  if (!ok) failed.push(s.name);
}

if (failed.length) {
  console.error(`\n✖ validate falló en: ${failed.join(", ")}`);
  process.exit(1);
}
console.log("\n✔ validate OK");
