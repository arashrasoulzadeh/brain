import { spawn } from "node:child_process";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";

// Invoke the installed CLI directly. This works on Windows without a shell
// and cannot implicitly download a formatter through npx.
const require = createRequire(import.meta.url);
const cli = join(dirname(require.resolve("prettier/package.json")), "bin", "prettier.cjs");
const formatter = spawn(process.execPath, [cli, "--write", "plugins/**/*.ts", "tests/**/*.ts"], {
  stdio: "inherit",
});

formatter.on("error", (error) => {
  process.stderr.write(`formatter could not start: ${error.message}\n`);
  process.exitCode = 1;
});
formatter.on("exit", (code) => process.exit(code ?? 1));
