// Bedient beide Oberflächen wie ein Mensch. Aufruf: node test.mjs assistent|dashboard
import { existsSync, readFileSync } from "node:fs";
import { chromium } from "playwright-core";

const { CODE, TOKEN, IP4, WEB } = process.env, PW = "vier zufaellige Woerter", N = `https://node.example.com:${WEB}`;
const b = await chromium.launch({ executablePath: "/usr/bin/chromium", args: ["--no-sandbox", `--host-resolver-rules=MAP node.example.com ${IP4}`] });
const neu = async (o = {}) => { const c = await b.newContext({ ignoreHTTPSErrors: true, locale: "de-DE", viewport: { width: 1200, height: 900 }, ...o }); const p = await c.newPage(); p.setDefaultTimeout(8000); p.on("pageerror", (e) => bad("Skriptfehler: " + e.message)); p.on("console", (m) => { if (m.type() === "error" && !/status of (4|5)\d\d/.test(m.text())) bad("Konsole: " + m.text()); }); return p; };
const ok = (s) => console.log("OK  ", s), bad = (s) => console.log("FAIL", s);
let nr = 0;
const pruef = async (s, f) => { try { const r = await f(); r === false ? bad(s) : ok(s); } catch (e) { for (const [i, x] of b.contexts().flatMap((c) => c.pages()).entries()) await x.screenshot({ path: `/bilder/fehler-${process.argv[2]}-${++nr}-${i}.png` }).catch(() => {}); bad(`${nr} ${s}: ${e.message.split("\n").slice(0, 3).join(" ")}`); } };
const bild = (p, n) => p.screenshot({ path: `/bilder/${n}.png`, fullPage: true });
const klick = (p, n) => p.getByRole("button", { name: n, exact: true }).click();
const sieht = (p, t, ms = 8000) => p.getByText(t).first().waitFor({ timeout: ms });
const fuell = (p, id, w) => p.locator("#" + id).fill(w);
const weiter = (p) => p.locator("a.knopf.haupt").click();

async function falsch(p, id, w, text) { await fuell(p, id, w); await pruef(`${id} „${w}“ abgelehnt`, () => p.locator(`#${id}-f`).getByText(text).waitFor()); }

if (process.argv[2] === "assistent") {
  const p = await neu(); await p.goto(N);
  await fuell(p, "code", "falsch"); await fuell(p, "passwort", PW); await fuell(p, "passwort2", PW + "x"); await klick(p, "Zugang anlegen");
  await pruef("verschiedene Passwörter abgelehnt", () => sieht(p, "Die beiden Passwörter sind verschieden."));
  await fuell(p, "passwort2", PW); await klick(p, "Zugang anlegen"); await pruef("falscher Einmalcode abgelehnt", () => sieht(p, "Der Einmalcode stimmt nicht"));
  await fuell(p, "code", CODE); await fuell(p, "passwort", "kurz"); await fuell(p, "passwort2", "kurz"); await klick(p, "Zugang anlegen"); await pruef("kurzes Passwort abgelehnt", () => sieht(p, "Bitte mindestens 12 Zeichen"));
  await fuell(p, "passwort", PW); await fuell(p, "passwort2", PW); await klick(p, "Zugang anlegen"); await pruef("Zugang angelegt, Assistent öffnet", () => sieht(p, "Hier landen alle Sicherungen"));
  await bild(p, "assistent-speicher"); await klick(p, "Diesen Datenträger verwenden"); await pruef("Speicher eingerichtet", () => sieht(p, "Dieser Datenträger ist eingerichtet")); await weiter(p);
  await fuell(p, "name", "Haus A"); await falsch(p, "domain", "keine domain", "vollständigen Namen"); await fuell(p, "domain", "example.com");
  await falsch(p, "hostname", "a.b.example.com", "genau eine Ebene"); await klick(p, "Vorschlag übernehmen: node.example.com");
  await fuell(p, "ionos_prefix", "prefix-a"); await pruef("halber API-Key abgelehnt", () => p.locator("#ionos_secret-f").getByText("zwei Teilen").waitFor()); await fuell(p, "ionos_secret", "secret-a"); await pruef("Eingaben gespeichert", () => sieht(p, "✓ Gespeichert"));
  await klick(p, "API-Key und Domain prüfen"); await pruef("API-Key wirklich geprüft", () => sieht(p, "Der API-Key ist gültig. Er gilt für 1 Domain(s)"));
  await klick(p, "DNS-Eintrag jetzt setzen"); await pruef("DNS-Eintrag wirklich gesetzt", () => sieht(p, "Der DNS-Eintrag bei IONOS steht auf 2001:db8:8a::10")); await klick(p, "DNS-Eintrag prüfen"); await pruef("DNS-Eintrag wirklich geprüft", () => sieht(p, "Der DNS-Eintrag zeigt auf diesen Node"));
  await bild(p, "assistent-ionos");
  await p.reload(); await sieht(p, "Du brauchst eine Domain"); await pruef("Abbruch verliert nichts, Geheimnis nur maskiert", async () => (await p.locator("#domain").inputValue()) === "example.com" && !(await p.locator("#ionos_secret").inputValue()).includes("secret-a") && !(await p.content()).includes("secret-a"));
  await weiter(p); await pruef("Zertifikat ausgestellt", async () => { for (let i = 0; i < 30; i++) { await klick(p, "Zertifikat prüfen"); await p.waitForTimeout(1000); if (await p.getByText("Zertifikat gültig bis").count()) return true; } return false; }); await weiter(p);
  await falsch(p, "wg_port", "80", "Zahl von 1024"); await falsch(p, "wg_port", "70000", "Zahl von 1024"); await fuell(p, "wg_port", "41820"); await klick(p, "Port prüfen"); await pruef("Port geprüft, Erreichbarkeit nicht als Erfolg gemeldet", () => sieht(p, /zeigt erst die Verbindung|nutzt diesen Port bereits/)); await weiter(p);
  // Kopplung: B lädt ein (dort über einen zweiten Browser nicht nötig, wir sind A)
  await klick(p, "Ich lade ein"); await p.locator("button.haupt", { hasText: "Einladung erstellen" }).click(); await sieht(p, "Diese Einladung enthält ein Geheimnis");
  await klick(p, "QR-Code zeigen"); await pruef("QR-Code der Einladung", () => p.locator("img.qr").waitFor()); await bild(p, "assistent-kopplung");
  const [d] = await Promise.all([p.waitForEvent("download"), klick(p, "Datei speichern")]); await d.saveAs("/bilder/einladung.txt");
  await fuell(p, "brief", "Unsinn"); await klick(p, "Kopplung abschließen"); await pruef("unbrauchbare Antwort abgelehnt", () => sieht(p, "Das ist keine Datei von TandemBackup"));
  await fuell(p, "brief", readFileSync("/bilder/einladung.txt", "utf8")); await klick(p, "Kopplung abschließen"); await pruef("eigene Einladung als Antwort abgelehnt", () => sieht(p, "Das ist eine Einladung, keine Antwort."));
  console.log("WARTE_AUF_ANTWORT"); for (let i = 0; i < 100 && !existsSync("/bilder/antwort.txt"); i++) await p.waitForTimeout(200);
  await fuell(p, "brief", readFileSync("/bilder/antwort.txt", "utf8").trim()); await klick(p, "Kopplung abschließen"); await pruef("gekoppelt, Prüfcode sichtbar", () => sieht(p, "Gekoppelt mit Haus-b")); await klick(p, "Der Code stimmt überein");
  await pruef("Tunnel steht", async () => { for (let i = 0; i < 25; i++) { await klick(p, "Tunnel prüfen"); await p.waitForTimeout(1000); if (await p.getByText("Der Tunnel steht.").count()) return true; } return false; }); await weiter(p);
  await klick(p, "Kopplungscode erzeugen"); const code = await p.locator(".code").innerText(); await bild(p, "assistent-geraet");
  // Agent-Oberfläche
  const a = await neu(); await a.goto("http://127.0.0.1:8484/"); await pruef("Agent ohne Schlüssel gesperrt", () => sieht(a, "Bitte die Oberfläche über das Startmenü")); await a.goto("http://127.0.0.1:8484/#" + TOKEN); await a.reload();
  await fuell(a, "host", "node.example.com"); await fuell(a, "code", "AAAAA-AAAAA"); await fuell(a, "name", "Laptop"); await a.locator("summary").click(); await fuell(a, "ip", IP4); await klick(a, "Koppeln"); await pruef("falscher Kopplungscode abgelehnt", () => sieht(a, "Der Kopplungscode ist falsch"));
  await fuell(a, "code", code); await klick(a, "Koppeln"); await pruef("Gerät gekoppelt", () => sieht(a, "Neues Repository anlegen")); await bild(a, "agent-repository"); await a.getByText("Neues Repository anlegen").click(); await klick(a, "Weiter"); await pruef("Repository angelegt", () => sieht(a, "Drucke das Notfallblatt"));
  const [nb] = await Promise.all([a.waitForEvent("popup"), a.getByText("Notfallblatt öffnen und drucken").click()]); await nb.waitForLoadState(); await bild(nb, "notfallblatt"); const pc = await nb.locator(".p").last().innerText(); await nb.close();
  await fuell(a, "pc", "1"); await klick(a, "Sicher abgelegt"); await pruef("falscher Prüfcode abgelehnt", () => sieht(a, "Der Prüfcode stimmt nicht")); await fuell(a, "pc", pc); await klick(a, "Sicher abgelegt"); await sieht(a, "Neuer Plan für Ordner");
  await klick(a, "Neuer Plan für Ordner"); await klick(a, "Speichern"); await pruef("Plan ohne Ordner abgelehnt", () => sieht(a, "Bitte mindestens einen Ordner wählen")); await a.locator(".dateien button", { hasText: "/" }).first().click(); await a.getByRole("button", { name: "/quelle sichern" }).click(); await bild(a, "agent-plan"); await klick(a, "Speichern");
  await pruef("Plan gespeichert", () => sieht(a, "täglich um 20:00")); await weiter(p); await pruef("Assistent erkennt das bestätigte Notfallblatt", () => sieht(p, "Das Notfallblatt ist bestätigt.")); await bild(p, "assistent-notfallblatt");
} else {
  const p = await neu(); await p.goto(N); await fuell(p, "passwort", "falsch falsch falsch"); await klick(p, "Anmelden"); await pruef("falsches Passwort abgelehnt", () => sieht(p, "Passwort oder Code ist falsch")); await fuell(p, "passwort", PW); await klick(p, "Anmelden"); await sieht(p, "Datenverkehr, letzte Stunde");
  await pruef("Dashboard: neuer Wert innerhalb von 5 s", async () => { const l = () => p.evaluate(() => document.querySelector(".diagramm tbody tr td")?.textContent ?? ""); const n = async () => p.locator(".diagramm svg polyline").first().getAttribute("points"); await p.waitForTimeout(2500); const v = await n(); void l; const t0 = Date.now(); while (await n() === v) { if (Date.now() - t0 > 5000) return false; await p.waitForTimeout(100); } return true; });
  await pruef("beide Stufen je Gerät sichtbar", async () => { await sieht(p, "Auf eigenem Node"); await p.locator("tr", { hasText: "Laptop" }).first().waitFor(); });
  await bild(p, "uebersicht-hell"); await p.locator(".diagramm svg").first().hover(); await pruef("Diagramm zeigt Werte beim Überfahren", () => p.locator(".tipp").waitFor());
  // Eine volle Stunde mit zehn Minuten Lücke, vom Browser gezeichnet
  await p.route("**/api/live", (r) => { const j = Math.floor(Date.now() / 1000), l = []; for (let t = j - 3600; t <= j; t += 10) if (j - t <= 1200 || j - t > 1800) l.push({ t, v: [2e6 + 1e6 * Math.sin(t / 200), 0, 8e5, 1.5e6], p: [4e11, 2e11, 5e10, 3e11] }); return r.fulfill({ contentType: "text/event-stream", body: `event: stunde\ndata: ${JSON.stringify(l)}\n\n` }); });
  await p.reload(); await pruef("Dashboard: volle Stunde, Lücke bleibt Lücke", async () => { await p.waitForFunction(() => document.querySelectorAll(".diagramm svg polyline").length === 6); return p.evaluate(() => { const x = [...document.querySelectorAll(".diagramm svg")[0].querySelectorAll("polyline")].map((l) => l.getAttribute("points").split(" ").map((q) => +q.split(",")[0])), svg = document.querySelector(".diagramm svg").viewBox.baseVal.width, w = svg - 76, a = x[0], b = x[3]; return Math.abs(a[0] - 66) < 3 && Math.abs(b[b.length - 1] - (svg - 10)) < 3 && Math.abs((b[0] - a[a.length - 1]) / w - 1 / 6) < 0.02; }); });
  await bild(p, "uebersicht-stunde"); await p.unroute("**/api/live"); await p.reload(); await sieht(p, "Datenverkehr, letzte Stunde");
  await p.locator("nav a", { hasText: "Geräte" }).click(); await p.getByRole("link", { name: "Laptop" }).first().click(); await p.locator("label.wahl", { hasText: "Räumt alte Sicherungen auf" }).locator("input").check(); await klick(p, "Repository prüfen"); await pruef("Auftrag über die Oberfläche", () => sieht(p, "✓ Auftrag erteilt"));
  for (const [n, h] of [["Verlauf", "Ersparnis"], ["Partner", "Platz auf diesem Node"], ["Wiederherstellen", "Das Gerät ist verloren"], ["Protokoll", "Zertifikat ausgestellt"], ["Einstellungen", "Aufbewahrung"]]) { await p.locator("nav a", { hasText: n }).click(); await pruef(`Seite ${n}`, () => sieht(p, h)); await p.waitForTimeout(400); await bild(p, "seite-" + n.toLowerCase()); }
  await falsch(p, "aufbewahrung", "immer", "Bitte eine Dauer"); await fuell(p, "aufbewahrung", "1y"); await falsch(p, "warn_stunden", "0", "Zahl von 1"); await fuell(p, "warn_stunden", "72");
  await pruef("alle Angaben des Assistenten in den Einstellungen", async () => { for (const id of ["name", "domain", "hostname", "ionos_prefix", "ionos_secret", "wg_port", "peer_name", "peer_hostname", "peer_port"]) if (!(await p.locator("#" + id).inputValue())) throw new Error(id + " leer"); await p.locator("input[name=acme]").first().waitFor(); await p.getByRole("button", { name: "Neu koppeln", exact: true }).waitFor(); await p.getByRole("button", { name: "Datenträger prüfen", exact: true }).waitFor(); });
  await falsch(p, "peer_hostname", "node.example.com", "dein eigener Name"); await fuell(p, "peer_hostname", "node.example.org"); await falsch(p, "wg_port", "80", "Zahl von 1024"); await fuell(p, "wg_port", "41820");
  await p.locator("#ionos_secret").focus(); await p.keyboard.press("End"); await p.keyboard.type("x"); await pruef("halb überschriebenes Geheimnis abgelehnt", () => p.locator("#ionos_secret-f").getByText("Punkte der verdeckten Anzeige").waitFor());
  await p.locator("#ionos_prefix").focus(); await p.locator("#ionos_secret").focus(); await p.locator("#ionos_secret").fill("secret-a"); await fuell(p, "name", "Haus A neu"); await pruef("geänderte Angaben gespeichert", async () => { await p.waitForTimeout(1500); await p.reload(); await p.waitForFunction(() => document.querySelector("#name")?.value === "Haus A neu"); });
  await klick(p, "DNS-Eintrag jetzt setzen"); await pruef("API-Key nach dem Ändern gültig", () => sieht(p, "Der DNS-Eintrag bei IONOS steht auf 2001:db8:8a::10")); await bild(p, "seite-einstellungen");
  const a = await neu(); await a.goto("http://127.0.0.1:8484/#" + TOKEN); await a.reload(); await sieht(a, "Bereit. Sicherungen laufen automatisch."); await a.waitForTimeout(500); await bild(a, "agent-uebersicht");
  await fuell(a, "host", "falsch.example.com:99"); await klick(a, "Adresse ändern"); await pruef("Agent: falsche Node-Adresse abgelehnt", () => sieht(a, "Node nicht erreichbar", 30000)); await a.reload(); await pruef("Agent: alte Node-Adresse bleibt", async () => { await a.locator("#host").waitFor(); return (await a.locator("#host").inputValue()).startsWith("node.example.com:"); });
  await a.getByRole("link", { name: "Dateien wiederherstellen" }).click(); await a.getByText("Kopie beim Partner (falls").click(); await a.getByRole("button", { name: "Öffnen" }).first().click(); await a.locator(".dateien button", { hasText: "quelle" }).click(); await a.getByLabel("Fotos").check(); await fuell(a, "ziel", "/zurueck"); await bild(a, "agent-wiederherstellen"); await klick(a, "Wiederherstellen"); await a.waitForTimeout(1500); await a.locator("nav a", { hasText: "Protokoll" }).click(); await pruef("Wiederherstellung aus der Kopie beim Partner", () => sieht(a, "Wiederherstellung nach /zurueck fertig"));
  const e = await neu({ locale: "en-GB", colorScheme: "dark", viewport: { width: 390, height: 800 } }); await e.goto(N); await fuell(e, "passwort", PW); await klick(e, "Sign in"); await sieht(e, "Traffic, last hour"); await e.waitForTimeout(2500); await bild(e, "uebersicht-dunkel-handy-en");
  await pruef("Englisch: Ampeltext übersetzt", async () => !/[äöüß]|gesichert/.test(await e.locator(".ampel").innerText())); await pruef("Handy: nichts ragt über den Rand", async () => e.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await e.locator("nav a", { hasText: "Log" }).click(); await e.locator("td").first().waitFor(); await pruef("Englisch: Protokoll übersetzt", async () => !/ (wurde|erfolgreich|ausgestellt|bitte) /i.test(await e.locator("main").innerText()));
}
console.log("FERTIG"); await b.close();
