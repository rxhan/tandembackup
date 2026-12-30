// Baut beide Oberflächen nach ../dist (Node) und ../agent/dist (Agent).
import { build } from "esbuild";
import { readFileSync, writeFileSync } from "node:fs";

for (const [name, ziel, titel] of [["node", "../dist", "TandemBackup"], ["agent", "../agent/dist", "TandemBackup Agent"]]) {
  const r = await build({
    entryPoints: [`${name}.tsx`, "stil.css"], outdir: ziel, bundle: true, minify: true, format: "esm", target: "es2022",
    jsx: "automatic", jsxImportSource: "preact", entryNames: "[name]-[hash]", metafile: true, legalComments: "eof",
  });
  const d = Object.keys(r.metafile.outputs).map((p) => p.split("/").pop());
  const html = readFileSync("index.html", "utf8").replace("TITEL", titel)
    .replace("SKRIPT", d.find((x) => x.endsWith(".js"))).replace("STIL", d.find((x) => x.endsWith(".css")));
  writeFileSync(`${ziel}/index.html`, html);
}
