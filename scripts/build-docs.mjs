import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

// Stage the documentation inside the frontend tree consumed by Go embed.
const root = fileURLToPath(new URL("../", import.meta.url));
const output = fileURLToPath(new URL("../web/dist/docs", import.meta.url));
const vitepress = fileURLToPath(new URL("../docs/node_modules/vitepress/bin/vitepress.js", import.meta.url));
const result = spawnSync(process.execPath, [vitepress, "build", "docs", "--base", "/docs/", "--outDir", output], {
  cwd: root,
  stdio: "inherit"
});
if (result.error) console.error(result.error.message);
process.exit(result.status ?? 1);
