// Prüft, ob en.json jeden Text der Oberfläche und jede Meldung des Servers enthält.
// Mit --liste werden die fehlenden Texte als JSON ausgegeben.
import { readdirSync, readFileSync } from "node:fs";

const en = JSON.parse(readFileSync("en.json", "utf8"));
const gefunden = new Set();
const lies = (s) => JSON.parse(`"${s}"`);
const gui = "../../pakete/windows/gui/";
for (const f of ["gemein.tsx", "diagramm.tsx", "node.tsx", ...readdirSync(gui).filter((x) => x.endsWith(".cs")).map((x) => gui + x)]) {
  for (const m of readFileSync(f, "utf8").matchAll(/\b(?:t|T|new AgentFehler)\("((?:[^"\\]|\\.)*)"/g)) gefunden.add(lies(m[1]));
}
// Go: deutsche Sätze in Meldungen. Verkettete Teile werden zu {0}, {1} …
const go = [];
for (const d of ["knoten", "agent", "protokoll", "lager", "config", "dnsprov", "adresse", "herkunft"]) {
  for (const f of readdirSync(`../../internal/${d}`)) if (f.endsWith(".go") && !f.endsWith("_test.go")) go.push(readFileSync(`../../internal/${d}/${f}`, "utf8"));
}
const text = go.join("\n");
const lit = String.raw`"(?:[^"\\\n]|\\.)*"`;
const aufruf = new RegExp(String.raw`(?:errors\.New|fmt\.Errorf|ereignis\([^,\n]+, [^,\n]+,|vermerk\([^,\n]+, [^,\n]+,|taeglich\([^,\n]+,|fehler\(w, http\.\w+,|schlecht|offen|ok|resticFehler\{"\w+",|return "(?:gruen|gelb|rot)",|Ergebnis\{"offen", fmt\.Sprintf|i\.Problem =|f\["?\w+"?\] =|notiz\(\w+,|":\s+)[ (]*(fmt\.Sprintf\()?(${lit}(?: ?\+ ?(?:${lit}|[\w.]+(?:\((?:[^()]|\([^()]*\))*\))?(?:\[[^\]]*\])?))*)`, "g");
for (const m of text.matchAll(aufruf)) {
  let n = 0, s = "";
  for (const x of m[2].matchAll(new RegExp(`(${lit})|([\\w.]+(?:\\((?:[^()]|\\([^()]*\\))*\\))?(?:\\[[^\\]]*\\])?)`, "g"))) s += x[1] ? lies(x[1].slice(1, -1)) : "\u0000";
  s = s.replace(/%%/g, "\u0001").replace(/%(?:\.\d)?[dsqvwf]|\u0000/g, () => `{${n++}}`).replace(/\u0001/g, "%").trim();
  if (/[A-ZÄÖÜ„{]/.test(s[0] ?? "") && /[a-zäöü]{3,}.* /.test(s) && !/^(SELECT|INSERT|UPDATE|DELETE|HTTP|PARTNER|Basic)/.test(s)) gefunden.add(s);
}
const fehlt = [...gefunden].filter((k) => !(k in en));
if (process.argv.includes("--liste")) console.log(JSON.stringify(fehlt, null, 0).replaceAll('","', '",\n"'));
else if (fehlt.length) { console.error(`${fehlt.length} Übersetzungen fehlen:\n` + fehlt.join("\n")); process.exit(1); }
else console.log(`${gefunden.size} Texte, alle übersetzt`);
const platz = (s) => [...new Set(s.match(/\{\d\}/g) ?? [])].sort().join();
const schief = Object.entries(en).filter(([k, v]) => platz(k) !== platz(v));
if (schief.length) { console.error("Platzhalter passen nicht:", schief.map(([k]) => k)); process.exit(1); }
