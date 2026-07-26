import { build } from "esbuild";
import { execSync } from "node:child_process";

const shared = {
  entryPoints: ["src/index.ts"],
  bundle: true,
  minify: true,
  sourcemap: true,
  target: ["es2020"],
};

// ESM build for bundlers / imports.
await build({ ...shared, format: "esm", outfile: "dist/cdp.esm.js" });

// IIFE build exposing a global `CDP` for <script> tags.
await build({ ...shared, format: "iife", globalName: "CDP", outfile: "dist/cdp.global.js" });

// WebEngage compat facade (migration Phase 3): an ESM build of createFacade for
// tests/bundlers, and a self-installing <script> build served at /webengage.js.
await build({ ...shared, entryPoints: ["src/compat/webengage.ts"], format: "esm", outfile: "dist/webengage.esm.js" });
await build({ ...shared, entryPoints: ["src/compat/webengage.install.ts"], format: "iife", outfile: "dist/webengage.global.js" });

// Type declarations (call the local tsc so it works without node_modules/.bin on PATH).
execSync("node ./node_modules/typescript/bin/tsc -p tsconfig.json", { stdio: "inherit" });

console.log("built dist/ (cdp.esm.js, cdp.global.js, *.d.ts)");
