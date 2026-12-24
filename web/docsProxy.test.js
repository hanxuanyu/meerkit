import assert from "node:assert/strict";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { loadConfigFromFile } from "vite";

const configFile = fileURLToPath(new URL("./vite.config.js", import.meta.url));
test("documentation proxy uses embedded backend by default and live docs when configured", async () => {
  const previous = process.env.MEERKIT_DOCS_DEV_URL;
  try {
    for (const target of [undefined, "http://127.0.0.1:5174", "http://127.0.0.1:5175"]) {
      if (target) process.env.MEERKIT_DOCS_DEV_URL = target;
      else delete process.env.MEERKIT_DOCS_DEV_URL;
      const loaded = await loadConfigFromFile({ command: "serve", mode: "development" }, configFile);
      const proxy = loaded.config.server.proxy;
      assert.equal(proxy["/docs"].target, target || "http://127.0.0.1:8080");
      assert.equal(proxy["/docs"].ws, true);
      assert.equal(typeof proxy["/docs"].configure, "function");
      assert.equal(proxy["/api"].target, "http://127.0.0.1:8080");
    }
  } finally {
    if (previous === undefined) delete process.env.MEERKIT_DOCS_DEV_URL;
    else process.env.MEERKIT_DOCS_DEV_URL = previous;
  }
});
