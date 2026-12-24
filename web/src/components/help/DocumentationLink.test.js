import assert from "node:assert/strict";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { createRequire } from "node:module";
import { build } from "esbuild";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";

const compiled = await build({
  stdin: { contents: `export { DocumentationLink } from './src/components/help/DocumentationLink.jsx';
export { Topbar } from './src/components/layout/Topbar.jsx';
export { PageChromeProvider } from './src/components/layout/PageChrome.jsx';
export { AuthForm } from './src/features/auth/AuthGate.jsx';
export { ThemeContext } from './src/lib/theme.js';`, resolveDir: fileURLToPath(new URL("../../../", import.meta.url)), loader: "jsx" },
  bundle: true, platform: "node", format: "cjs", packages: "external", write: false,
  plugins: [{ name: "omit-app", setup(api) {
    api.onResolve({ filter: /(?:app\/App|pages\/PublicStatusBoardPage)$/ }, (args) => ({ path: args.path, namespace: "test-stub" }));
    api.onLoad({ filter: /.*/, namespace: "test-stub" }, () => ({ contents: "export const App = () => null; export const PublicStatusBoardPage = () => null;", loader: "js" }));
  } }], logLevel: "silent"
});
const module = { exports: {} };
new Function("require", "module", "exports", compiled.outputFiles[0].text)(createRequire(import.meta.url), module, module.exports);
const { DocumentationLink, Topbar, PageChromeProvider, AuthForm, ThemeContext } = module.exports;

function assertDocumentationLink(html) {
  assert.match(html, /href="\/docs\/"/);
  assert.match(html, /target="_blank"/);
  assert.match(html, /rel="noopener noreferrer"/);
  assert.match(html, /aria-label="使用文档（新标签页打开）"/);
}

test("documentation link is a regular public anchor", () => {
  assertDocumentationLink(renderToStaticMarkup(React.createElement(DocumentationLink)));
});

test("login and initial setup expose documentation without authentication", () => {
  for (const mode of ["login", "setup"]) {
    const html = renderToStaticMarkup(React.createElement(AuthForm, { mode, onSubmit() {} }));
    assertDocumentationLink(html);
    assert.match(html, /auth-actions/);
    assert.match(html, /使用文档<\/span>/);
  }
});

test("application topbar exposes documentation", () => {
  const html = renderToStaticMarkup(React.createElement(ThemeContext.Provider, { value: { mode: "light", setTheme() {} } }, React.createElement(PageChromeProvider, null, React.createElement(Topbar, { activePage: "monitors" }))));
  assertDocumentationLink(html);
});
