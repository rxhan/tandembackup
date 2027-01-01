// Oberfläche des Nodes.
import { render } from "preact";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { Diagramm, type Punkt } from "./diagramm";
import { api, dauer, Feld, FelderFehler, groesse, herunterladen, Karte, Knopf, Kopf, Meldung, setzeKopf, Sprachwahl, type Stufe, t, ts, useDaten, useWeg, vor, Zeichen, zeitpunkt, zahl } from "./gemein";

type Plan = { name: string; zeit: string; letzte: number; naechste: number };
type Geraet = { id: string; name: string; system: string; repo: string; verwaltung: boolean; gesperrt: boolean; eingerichtet: boolean; gesehen: number; gesichert: number; beim_partner: number; rein: number; raus: number; version: string; plaene: Plan[] | null };
type Repo = { id: string; name: string; bytes: number; rueckstand: number; code: string; bestaetigt: boolean; testrestore: number; pruefung: number; wartung: number };
type Status = {
  zeit: number; version: string; neue_version: string; name: string; hostname: string; web_hostname: string; web_port: number; assistent_fertig: boolean; gekoppelt: boolean; warn_stunden: number;
  geraete: Geraet[]; repos: Repo[]; weiterleitung: { repo: string; gesamt: number; fertig: number; beginn: number; rest_sekunden: number }[];
  speicher: { eingerichtet: boolean; gesamt: number; frei: number; sd_karte: boolean; systemdatentraeger: boolean; problem?: string }; letzte_pruefung: number;
  partner: { name: string; hostname: string; zuletzt: number; version: string; limit: number; belegt: number; repos: { id: string; bytes: number; code: string; bestaetigt: boolean }[]; code: string; code_ok: boolean; gast_limit: number; gast_belegt: number };
  tunnel: { handshake: number; adresse: string; eigene_adresse: string; latenz_ms: number; verworfen: Record<string, number>; firewall_ok: boolean; mtu: number };
  system: { temperatur?: number; memtotal?: number; memavailable?: number }; ampel: { stufe: "gruen" | "gelb" | "rot"; text: string };
};
type Ergebnis = { stufe: "ok" | "fehler" | "offen"; text: string };
type Werte = Record<string, any>;
const alsStufe = (s: string): Stufe => ({ ok: "gut", gruen: "gut", info: "gut", gelb: "warn", warnung: "warn", rot: "schlecht", fehler: "schlecht" } as Record<string, Stufe>)[s] ?? "offen";
const tempo = (n: number) => `${groesse(n)}/s`;
const verkehr = () => [{ name: t("Geräte → Node"), farbe: "var(--s1)" }, { name: t("Vom Partner empfangen"), farbe: "var(--s2)" }, { name: t("Zum Partner gesendet"), farbe: "var(--s3)" }];
const platz = () => [{ name: t("Eigene Sicherungen"), farbe: "var(--s1)" }, { name: t("Kopie des Partners"), farbe: "var(--s2)" }, { name: t("Rückfallstände"), farbe: "var(--s3)" }, { name: t("Frei"), farbe: "var(--frei)" }];

// --- Einstellungen bearbeiten: speichert nach kurzer Pause, sobald das Format stimmt.
function useWerte() {
  const { d, neu } = useDaten<{ werte: Werte; fest: string[] | null }>("/api/einstellungen");
  const [w, setzeW] = useState<Werte>({}); const [f, setzeF] = useState<Record<string, string>>({}); const [z, setzeZ] = useState("");
  const offen = useRef<Werte>({}); const uhr = useRef(0);
  const speichern = async () => {
    clearTimeout(uhr.current); const s = offen.current; if (!Object.keys(s).length) return;
    try { await api("PATCH", "/api/einstellungen", s); offen.current = {}; setzeF({}); setzeZ("ok"); }
    catch (e) { setzeZ(""); if (e instanceof FelderFehler) setzeF(e.felder); else setzeF({ _: (e as Error).message }); throw e; }
  };
  const setze = (n: string, v: any) => { offen.current = { ...offen.current, [n]: v }; setzeW((a) => ({ ...a, [n]: v })); setzeZ("…"); clearTimeout(uhr.current); uhr.current = window.setTimeout(() => void speichern().catch(() => {}), 700); };
  const wert = (n: string) => n in w ? w[n] : d?.werte[n] ?? "";
  const feld = (n: string, zahlfeld?: boolean) => ({ name: n, wert: zahlfeld && wert(n) === 0 && n === "wg_port" ? "" : wert(n), fehler: f[n], fest: d?.fest?.includes(n), typ: zahlfeld ? "number" : "text", setze: (v: string) => setze(n, zahlfeld ? Math.trunc(Number(v)) || 0 : v.trim()) });
  return { bereit: !!d, wert, feld, setze, speichern, neu, stand: z, fehler: f };
}
type W = ReturnType<typeof useWerte>;
const Stand = ({ w }: { w: W }) => <p class="hinweis" role="status">{w.fehler._ ? <Meldung stufe="schlecht">{w.fehler._}</Meldung> : Object.keys(w.fehler).length ? t("Noch nicht gespeichert, bitte die markierten Felder prüfen.") : w.stand === "ok" ? "✓ " + t("Gespeichert") : w.stand === "…" ? t("Wird gespeichert …") : ""}</p>;

function Pruefung({ was, w, titel, auto }: { was: string; w?: W; titel: string; auto?: boolean }) {
  const [e, setze] = useState<Ergebnis | null>(null);
  const tu = async () => { await w?.speichern(); setze(await api<Ergebnis>("POST", `/api/pruefen/${was}`)); };
  useEffect(() => { if (auto) void tu().catch(() => {}); }, []);
  return <div><div class="knoepfe"><Knopf tu={tu}>{titel}</Knopf></div>{e && <Meldung stufe={alsStufe(e.stufe)}>{ts(e.text)}</Meldung>}</div>;
}

// --- Anmeldung
function Anmelden({ neu, totp, fertig }: { neu: boolean; totp: boolean; fertig: () => void }) {
  const [p, setzeP] = useState(""); const [p2, setzeP2] = useState(""); const [c, setzeC] = useState("");
  const tu = async () => {
    if (neu && p !== p2) throw new Error(t("Die beiden Passwörter sind verschieden."));
    await api("POST", neu ? "/api/einrichten" : "/api/anmelden", { Passwort: p, Code: c }); fertig();
  };
  return <main class="schmal"><div style="display:flex;justify-content:end"><Sprachwahl /></div><h1>TandemBackup</h1>
    <form class="karte" onSubmit={(e) => { e.preventDefault(); (e.currentTarget.querySelector("button.haupt") as HTMLButtonElement).click(); }}>
      <h2>{neu ? t("Willkommen. Lege deinen Zugang an.") : t("Anmelden")}</h2>
      {neu && <Feld name="code" titel={t("Einmalcode")} hilfe={t("Er steht im Container-Log. Auf dem Gerät eingeben: docker compose logs node")} wert={c} setze={setzeC} auto="one-time-code" />}
      <Feld name="passwort" typ="password" titel={t("Passwort")} hilfe={neu ? t("Mindestens 12 Zeichen, zum Beispiel vier zufällige Wörter. Es schützt nur diese Oberfläche und ist nicht das Passwort deiner Sicherungen.") : ""} wert={p} setze={setzeP} auto={neu ? "new-password" : "current-password"} />
      {neu && <Feld name="passwort2" typ="password" titel={t("Passwort wiederholen")} hilfe="" wert={p2} setze={setzeP2} auto="new-password" />}
      {!neu && totp && <Feld name="totp" titel={t("Code aus der Authenticator-App")} hilfe={t("Sechs Ziffern, wechseln alle 30 Sekunden.")} wert={c} setze={setzeC} auto="one-time-code" />}
      <div class="knoepfe"><Knopf haupt tu={tu}>{neu ? t("Zugang anlegen") : t("Anmelden")}</Knopf></div><input type="submit" hidden />
    </form></main>;
}

// --- Assistent
const schritte = () => [["speicher", t("Speicher")], ["ionos", t("IONOS und Domain")], ["zertifikat", t("Zertifikat")], ["wireguard", "WireGuard"], ["partner", t("Partner")], ["geraet", t("Erstes Gerät")], ["notfallblatt", t("Notfallblatt")]] as const;
function Assistent({ s, schritt, neu }: { s: Status; schritt?: string; neu: () => Promise<void> }) {
  const w = useWerte(); const sch = schritte(); const ziel = useRef("");
  useEffect(() => { if (!schritt && ziel.current) history.replaceState(null, "", `#/assistent/${ziel.current}`), dispatchEvent(new Event("hashchange")); }); // Schritt festhalten, damit er nicht von selbst weiterspringt
  if (!w.bereit) return null;
  const fertig: Record<string, boolean> = { speicher: s.speicher.eingerichtet, ionos: !!(w.wert("domain") && w.wert("hostname") && w.wert("ionos_secret") && w.wert("name")), zertifikat: w.wert("acme_server") !== "letsencrypt_test", wireguard: !!w.wert("wg_port"), partner: s.gekoppelt && s.partner.code_ok, geraet: s.geraete.length > 0, notfallblatt: s.geraete.some((g) => g.eingerichtet && g.system !== "android") };
  const akt = Math.max(0, schritt ? sch.findIndex(([x]) => x === schritt) : sch.findIndex(([x]) => !fertig[x])); const id = sch[akt]![0]; ziel.current = id;
  return <div class="schmal"><h1>{t("Einrichtung")}</h1><p class="hinweis">{t("Jeder Schritt wird sofort gespeichert und lässt sich jederzeit wiederholen.")}</p>
    <ol class="schritte"><li><a href="#/assistent/speicher"><Zeichen stufe="gut" />{t("Admin-Zugang")}</a></li>{sch.map(([x, n]) => <li><a href={`#/assistent/${x}`} aria-current={x === id ? "step" : undefined}><Zeichen stufe={fertig[x] ? "gut" : "offen"} />{n}</a></li>)}</ol>
    <section class="karte" key={id}><h2>{sch[akt]![1]}</h2>
      {id === "speicher" && <Speicher s={s} neu={neu} />}
      {id === "ionos" && <Ionos w={w} />}
      {id === "zertifikat" && <Zertifikat w={w} />}
      {id === "wireguard" && <WireGuard w={w} />}
      {id === "partner" && <Kopplung s={s} neu={neu} />}
      {id === "geraet" && <NeuesGeraet s={s} />}
      {id === "notfallblatt" && <><p>{t("Deine Sicherungen sind mit einem Passwort verschlüsselt, das nur auf deinen Geräten liegt. Dieser Node kennt es nicht.")}</p>
        <Meldung stufe="warn"><strong>{t("Ohne dieses Passwort sind die Daten endgültig verloren.")}</strong> {t("Niemand kann es zurücksetzen.")}</Meldung>
        <p>{t("Der Agent auf deinem Gerät erstellt das Notfallblatt. Drucke es zweimal, lege es sicher ab und gib den Prüfcode vom Blatt im Agent ein. Erst danach beginnen die Sicherungen.")}</p>
        {fertig.notfallblatt ? <Meldung stufe="gut">{t("Das Notfallblatt ist bestätigt.")}</Meldung> : <Meldung stufe="offen">{t("Noch hat kein Gerät das Notfallblatt bestätigt.")}</Meldung>}</>}
      <div class="knoepfe" style="justify-content:space-between">
        {akt > 0 ? <a class="knopf" href={`#/assistent/${sch[akt - 1]![0]}`}>{t("Zurück")}</a> : <span />}
        {akt < sch.length - 1 ? <a class="knopf haupt" href={`#/assistent/${sch[akt + 1]![0]}`}>{fertig[id] ? t("Weiter") : t("Später, weiter")}</a>
          : <Knopf haupt tu={async () => { await api("PATCH", "/api/einstellungen", { assistent_fertig: true }); await neu(); location.hash = "#/"; }}>{t("Einrichtung abschließen")}</Knopf>}
      </div></section></div>;
}

function Speicher({ s, neu }: { s: Status; neu: () => Promise<void> }) {
  return <><p>{t("Hier landen alle Sicherungen. Der Ordner steht als TB_SPEICHER in der Datei .env. Verwende eine SSD oder Festplatte, keine SD-Karte.")}</p>
    <dl><dt>{t("Größe")}</dt><dd>{groesse(s.speicher.gesamt)}</dd><dt>{t("Frei")}</dt><dd>{groesse(s.speicher.frei)}</dd></dl>
    <Pruefung was="speicher" titel={t("Datenträger prüfen")} auto />
    {s.speicher.eingerichtet ? <Meldung stufe="gut">{t("Dieser Datenträger ist eingerichtet. Fehlt er später, schreibt der Node nirgendwo anders hin.")}</Meldung>
      : <div class="knoepfe"><Knopf haupt tu={async () => { await api("POST", "/api/speicher"); await neu(); }}>{t("Diesen Datenträger verwenden")}</Knopf></div>}</>;
}
function Ionos({ w }: { w: W }) {
  const dom = w.wert("domain") as string;
  return <><p>{t("Du brauchst eine Domain bei IONOS. Über sie finden sich die beiden Nodes, auch wenn sich deine Internetadresse ändert.")}</p>
    <Feld {...w.feld("name")} titel={t("Name dieses Nodes")} hilfe={t("Diesen Namen sieht auch dein Tandempartner.")} vorschlag={w.wert("name") ? undefined : t("Zuhause")} setze={(v) => w.setze("name", v)} />
    <Feld {...w.feld("domain")} titel={t("Deine Domain")} hilfe={t("Ohne www, so wie sie im IONOS-Konto steht.")} platz="example.com" />
    <Feld {...w.feld("hostname")} titel={t("Adresse dieses Nodes")} hilfe={t("Ein frei wählbarer Name vor deiner Domain. Der Node legt den DNS-Eintrag dafür selbst an und hält ihn aktuell. Nimm einen Namen, den du sonst nicht nutzt.")} platz="node.example.com" vorschlag={dom ? `node.${dom}` : undefined} />
    <Feld {...w.feld("web_hostname")} titel={t("Eigene Adresse der Weboberfläche (freiwillig)")} hilfe={t("Leer lassen, um die Adresse des Nodes zu nutzen. Sonst ein Name in einer Domain deines IONOS-Kontos. Das Zertifikat gilt dann nur für diesen Namen. Den Eintrag dafür legst du selbst in deinem internen DNS an, bei IONOS ist keiner nötig.")} platz="backup.example.com" />
    <Feld {...w.feld("ionos_prefix")} titel={t("API-Key: Prefix")} hilfe={t("Öffentlicher Teil des API-Keys aus dem IONOS Developer Portal. Er dient für den DNS-Eintrag und das Zertifikat.")} />
    <Feld {...w.feld("ionos_secret")} typ="password" titel={t("API-Key: Secret")} hilfe={t("Geheimer Teil, wird bei IONOS nur einmal angezeigt. Er bleibt auf diesem Node und gehört nie auf den Node deines Tandempartners.")} />
    <Stand w={w} /><Pruefung was="apikey" w={w} titel={t("API-Key und Domain prüfen")} /><Pruefung was="dyndns" w={w} titel={t("DNS-Eintrag jetzt setzen")} /><Pruefung was="aaaa" w={w} titel={t("DNS-Eintrag prüfen")} />{w.wert("web_hostname") && <Pruefung was="web" w={w} titel={t("Adresse der Weboberfläche prüfen")} />}</>;
}
function Zertifikat({ w }: { w: W }) {
  const a = w.wert("acme_server");
  return <><p>{t("Mit dem Zertifikat ist die Verbindung zu dieser Oberfläche und von deinen Geräten verschlüsselt und echt. Es wird kostenlos von Let's Encrypt ausgestellt und selbst erneuert.")}</p>
    {[["letsencrypt_test", t("Probelauf"), t("Zum Testen der Zugangsdaten. Browser und Geräte vertrauen diesem Zertifikat nicht.")], ["letsencrypt", t("Echtes Zertifikat"), t("Wähle dies, sobald der Probelauf geklappt hat. Bei zu vielen Fehlversuchen sperrt Let's Encrypt für einige Zeit.")]].map(([v, n, h]) =>
      <label class="wahl"><input type="radio" name="acme" checked={a === v} disabled={w.feld("acme_server").fest} onChange={() => w.setze("acme_server", v)} /><span><strong>{n}</strong><small class="hinweis">{h}</small></span></label>)}
    <Stand w={w} /><Pruefung was="zertifikat" w={w} titel={t("Zertifikat prüfen")} auto /></>;
}
function WireGuard({ w }: { w: W }) {
  const zufall = useMemo(() => String(49152 + (crypto.getRandomValues(new Uint32Array(1))[0]! % 16000)), []);
  return <><p>{t("WireGuard ist der verschlüsselte Tunnel zwischen den beiden Nodes. Schlüssel und Tunneladressen entstehen automatisch.")}</p>
    <Feld {...w.feld("wg_port", true)} titel={t("UDP-Port")} hilfe={t("Ein zufälliger hoher Port fällt weniger auf. Er muss im Router freigegeben werden.")} vorschlag={w.wert("wg_port") ? undefined : zufall} min={1024} max={65535} />
    <Stand w={w} /><Pruefung was="wgport" w={w} titel={t("Port prüfen")} />
    <h3>{t("Freigabe im Router")}</h3><p>{t("FRITZ!Box: Internet > Freigaben > Portfreigaben > Gerät für Freigaben hinzufügen > diesen Node wählen > Neue Freigabe > Andere Anwendung, Protokoll UDP, Port {0}, nur IPv6.", w.wert("wg_port") || "…")}</p>
    <p class="hinweis">{t("Eine Freigabe an einem der beiden Standorte genügt, an beiden ist es zuverlässiger. Gib sonst nichts frei, auch nicht diese Oberfläche.")}</p></>;
}

function DateiEingabe({ setze }: { setze: (s: string) => void }) {
  const [f, setzeF] = useState("");
  return <div class="feld"><label for="datei">{t("Datei oder Foto des QR-Codes auswählen")}</label><input id="datei" type="file" accept=".txt,.tandembackup,text/plain,image/*" onChange={async (e) => {
    const d = e.currentTarget.files?.[0]; if (!d) return; setzeF("");
    if (!d.type.startsWith("image/")) return setze(await d.text());
    const B = (window as any).BarcodeDetector; const l = B ? await new B({ formats: ["qr_code"] }).detect(await createImageBitmap(d)).catch(() => []) : [];
    if (l[0]) setze(l[0].rawValue); else setzeF(B ? t("Kein QR-Code erkannt. Bitte ein schärferes Foto oder die Datei verwenden.") : t("Dieser Browser kann keine QR-Codes lesen. Bitte die Datei verwenden."));
  }} />{f && <Meldung stufe="schlecht">{f}</Meldung>}</div>;
}
function Brief({ text, name, was }: { text: string; name: string; was: string }) {
  const [bild, setze] = useState("");
  return <><Meldung stufe="warn">{was}</Meldung><div class="knoepfe"><Knopf haupt tu={() => herunterladen(name, text)}>{t("Datei speichern")}</Knopf><Knopf tu={() => navigator.clipboard.writeText(text)} fertig={t("Kopiert")}>{t("Text kopieren")}</Knopf><Knopf tu={async () => setze(URL.createObjectURL(await api<Blob>("POST", "/api/qr", { Text: text })))}>{t("QR-Code zeigen")}</Knopf></div>{bild && <img class="qr" src={bild} alt="QR" />}</>;
}
function Kopplung({ s, neu }: { s: Status; neu: () => Promise<void> }) {
  const [weg, setzeWeg] = useState<"" | "ein" | "an">(""); const [ein, setzeEin] = useState(""); const [ant, setzeAnt] = useState(""); const [text, setzeText] = useState("");
  if (s.gekoppelt && !weg) return <>
    <Meldung stufe="gut">{t("Gekoppelt mit {0} ({1}).", s.partner.name || "?", s.partner.hostname)}</Meldung>
    {ant && <><h3>{t("Antwort zurücksenden")}</h3><Brief text={ant} name="antwort.tandembackup" was={t("Schicke diese Antwort deinem Tandempartner. Sie ist nur für ihn bestimmt.")} /></>}
    {s.partner.code && !s.partner.code_ok && <><h3>{t("Prüfcode vergleichen")}</h3><p>{t("Rufe deinen Tandempartner an. Bei ihm muss derselbe Code stehen. Weicht er ab, hat jemand die Einladung verändert: Dann neu koppeln.")}</p><p class="code">{s.partner.code}</p><div class="knoepfe"><Knopf haupt tu={async () => { await api("POST", "/api/partner/code"); await neu(); }}>{t("Der Code stimmt überein")}</Knopf></div></>}
    <Pruefung was="partner_dns" titel={t("Adresse des Partners prüfen")} /><Pruefung was="tunnel" titel={t("Tunnel prüfen")} auto />
    <div class="knoepfe"><button type="button" onClick={() => setzeWeg("ein")}>{t("Neu koppeln")}</button></div></>;
  const eingabe = (n: string, tu: () => Promise<void>, knopf: string) => <><DateiEingabe setze={setzeText} /><div class="feld"><label for="brief">{n}</label><textarea id="brief" rows={4} value={text} onInput={(e) => setzeText(e.currentTarget.value)} /></div><div class="knoepfe"><Knopf haupt gesperrt={!text} tu={tu}>{knopf}</Knopf></div></>;
  return <><p>{t("Einer von euch erstellt eine Einladung, der andere nimmt sie an. Schickt die Datei über einen vertraulichen Weg, zum Beispiel einen verschlüsselten Messenger.")}</p>
    {s.gekoppelt && <Meldung stufe="warn">{t("Neu koppeln trennt die bestehende Verbindung. Vorhandene Sicherungen bleiben erhalten.")}</Meldung>}
    <div class="knoepfe"><button type="button" aria-pressed={weg === "ein"} class={weg === "ein" ? "haupt" : ""} onClick={() => { setzeWeg("ein"); setzeText(""); }}>{t("Ich lade ein")}</button><button type="button" aria-pressed={weg === "an"} class={weg === "an" ? "haupt" : ""} onClick={() => { setzeWeg("an"); setzeText(""); }}>{t("Ich habe eine Einladung")}</button></div>
    {weg === "ein" && <><h3>1. {t("Einladung erstellen")}</h3>{ein ? <Brief text={ein} name="einladung.tandembackup" was={t("Diese Einladung enthält ein Geheimnis. Schicke sie nur deinem Tandempartner.")} /> : <div class="knoepfe"><Knopf haupt tu={async () => { setzeEin((await api("POST", "/api/partner/einladung")).text); await neu(); }}>{t("Einladung erstellen")}</Knopf></div>}
      <h3>2. {t("Antwort deines Tandempartners einlesen")}</h3>{eingabe(t("Inhalt der Antwort"), async () => { await api("POST", "/api/partner/abschliessen", { Text: text }); await neu(); setzeWeg(""); }, t("Kopplung abschließen"))}</>}
    {weg === "an" && eingabe(t("Inhalt der Einladung"), async () => { setzeAnt((await api("POST", "/api/partner/annehmen", { Text: text })).text); await neu(); setzeWeg(""); }, t("Einladung annehmen"))}</>;
}

const Downloads = () => <><ul>{[["tandembackup-agent-setup.exe", "Windows 10/11"], ["tandembackup-agent_amd64.deb", "Debian, Ubuntu, Proxmox VE (PC, amd64)"], ["tandembackup-agent_arm64.deb", "Raspberry Pi OS, Debian (arm64)"]].map(([d, n]) => <li><a href={`/download/${d}`} download>{n}</a></li>)}</ul>
  <p class="hinweis">{t("Die Pakete passen zur Version dieses Nodes. Eine vorhandene Installation wird aktualisiert, ihre Einstellungen bleiben.")} <a href="/download/SHA256SUMS" download>{t("Prüfsummen")}</a></p></>;
function NeuesGeraet({ s }: { s: Status }) {
  const [art, setzeArt] = useState("windows"); const [eigenes, setzeE] = useState(false); const [code, setzeC] = useState<{ code: string; minuten: number } | null>(null);
  const [name, setzeN] = useState(""); const [zug, setzeZ] = useState<{ adresse: string; nutzer: string; passwort: string } | null>(null);
  const host = `${s.web_hostname || "node.example.com"}:${s.web_port}`;
  return <><div class="feld"><label for="art">{t("Welches Gerät?")}</label><select id="art" value={art} onChange={(e) => { setzeArt(e.currentTarget.value); setzeC(null); }}><option value="windows">Windows 10/11</option><option value="linux">Linux</option><option value="proxmox">Proxmox VE</option><option value="android">Android</option></select></div>
    {art !== "android" ? <>
      <label class="wahl"><input type="checkbox" checked={eigenes} onChange={(e) => { setzeE(e.currentTarget.checked); setzeC(null); }} /><span><strong>{t("Eigenes Repository für dieses Gerät")}</strong><small class="hinweis">{t("Normal teilen sich alle Geräte im Haushalt ein Repository und sparen so Platz; mit einem eigenen kann kein anderes Gerät diese Daten lesen, gleiche Dateien belegen aber doppelt Platz.")}</small></span></label>
      <ol><li>{art === "windows" ? <>{t("Das Installationsprogramm auf dem Gerät herunterladen und ausführen.")}<br /><a class="knopf" href="/download/tandembackup-agent-setup.exe" download>{t("Für Windows herunterladen")}</a></> : <>{t("Den Agent auf dem Gerät herunterladen und installieren:")}<pre>{`wget -O /tmp/tandembackup-agent.deb "https://${host}/download/tandembackup-agent_$(dpkg --print-architecture).deb"\nsudo apt install /tmp/tandembackup-agent.deb`}</pre></>}</li>
        <li>{art === "windows" ? t("Im Startmenü „TandemBackup“ öffnen.") : t("Einrichtung starten: sudo tandembackup-agent einrichten")}</li><li>{t("Dort Adresse und Code eingeben:")}</li></ol>
      <dl><dt>{t("Adresse des Nodes")}</dt><dd><code>{host}</code></dd></dl>
      {code && <p><span class="code">{code.code}</span><small class="hinweis">{t("Einmal gültig, {0} Minuten lang.", code.minuten)}</small></p>}
      <div class="knoepfe"><Knopf haupt tu={async () => setzeC(await api("POST", "/api/geraete/code", { eigenes_repo: eigenes }))}>{code ? t("Neuen Code erzeugen") : t("Kopplungscode erzeugen")}</Knopf></div>
      {art === "proxmox" && <p class="hinweis">{t("Hinweis: Ohne Proxmox Backup Server wird jede VM bei jeder Sicherung vollständig gelesen. Übertragen und gespeichert werden trotzdem nur Änderungen.")}</p>}
    </> : <>
      <p>{t("Auf dem Smartphone sichert die freie App ResticDroid aus dem F-Droid-Store. Das Handy bekommt ein eigenes Repository mit eigenem Passwort.")}</p>
      <Meldung stufe="warn">{t("Ohne Root erreicht die App nur frei zugängliche Dateien wie Fotos, Videos und Downloads. App-interne Daten wie Chatverläufe sind nicht enthalten.")}</Meldung>
      {!zug ? <><Feld name="handy" titel={t("Name des Handys")} hilfe={t("Zur Anzeige in dieser Oberfläche.")} wert={name} setze={setzeN} /><div class="knoepfe"><Knopf haupt tu={async () => setzeZ(await api("POST", "/api/geraete/android", { Name: name }))}>{t("Zugang anlegen")}</Knopf></div></>
        : <><Meldung stufe="warn">{t("Diese Zugangsdaten werden nur jetzt angezeigt.")}</Meldung><dl>{([[t("Repository-Typ"), "Rest"], [t("Adresse"), zug.adresse], [t("Benutzername"), zug.nutzer], [t("Zugangspasswort"), zug.passwort]] as const).map(([a, b]) => <><dt>{a}</dt><dd><code>{b}</code> <Knopf klein tu={() => navigator.clipboard.writeText(b)} fertig={t("Kopiert")}>{t("Kopieren")}</Knopf></dd></>)}</dl>
          <ol><li>{t("In ResticDroid unter „Repositories“ ein neues Repository vom Typ Rest anlegen und die Angaben oben eintragen.")}</li><li>{t("Als Repository-Passwort ein neues, langes Passwort wählen und aufschreiben. Ohne dieses Passwort sind die Daten endgültig verloren.")}</li><li>{t("Unter „Profiles“ ein Profil anlegen, zum Beispiel für Fotos, dieses Repository auswählen, den Zeitplan einstellen und Sicherungen nur im WLAN erlauben.")}</li><li>{t("Das automatische Löschen alter Sicherungen in der App abschalten. Der Node lehnt es ab, und die App würde Fehler melden.")}</li></ol></>}
    </>}</>;
}

// --- Übersicht
function useLive() {
  const [p, setze] = useState<{ t: number; v: number[]; p: number[] }[]>([]); const [an, setzeAn] = useState(false);
  useEffect(() => {
    const q = new EventSource("/api/live");
    q.addEventListener("stunde", (e) => { setze(JSON.parse(e.data)); setzeAn(true); });
    q.addEventListener("punkt", (e) => { const n = JSON.parse(e.data); setze((a) => [...a.filter((x) => x.t > n.t - 3600 && x.t < n.t), n]); });
    q.onerror = () => setzeAn(false);
    return () => q.close();
  }, []);
  return { p, an };
}
const pv = (l: { t: number; v: number[] }[]): Punkt[] => l.map((x) => ({ t: x.t, v: [x.v[0]!, x.v[2]!, x.v[3]!] }));

function Uebersicht({ s, neu }: { s: Status; neu: () => Promise<void> }) {
  const live = useLive(); const jetzt = live.p.at(-1)?.t ?? s.zeit; const letzter = live.p.at(-1);
  const rueck = s.repos.reduce((a, r) => a + r.rueckstand, 0); const rest = s.weiterleitung.reduce((a, r) => a + r.rest_sekunden, 0); const frisch = s.zeit - s.tunnel.handshake < 180;
  return <>
    <h1>{s.name || "TandemBackup"}</h1>
    <Karte><div class="ampel"><Zeichen stufe={alsStufe(s.ampel.stufe)} /><span>{ts(s.ampel.text)}</span></div>
      {!s.assistent_fertig && <div class="knoepfe"><a class="knopf haupt" href="#/assistent">{t("Einrichtung fortsetzen")}</a></div>}</Karte>
    {s.neue_version && <Meldung stufe="offen">{t("Version {0} ist verfügbar. Aktualisieren: docker compose pull && docker compose up -d", s.neue_version)}</Meldung>}
    {s.repos.filter((r) => r.code && s.gekoppelt && !r.bestaetigt).map((r) => <Meldung stufe="warn">{t("Damit alte Sicherungen auch beim Partner aufgeräumt werden, muss er diesen Prüfcode bestätigen: {0}", r.code)}</Meldung>)}
    {s.partner.repos.filter((r) => r.code && !r.bestaetigt).map((r) => <Meldung stufe="warn">{t("Dein Tandempartner möchte künftig alte Sicherungen aufräumen. Vergleiche am Telefon den Prüfcode seines Verwaltungsgeräts:")} <strong>{r.code}</strong> <Knopf klein tu={async () => { await api("POST", `/api/partner/schluessel/${r.id}`, { Text: r.code }); await neu(); }}>{t("Der Code stimmt überein")}</Knopf></Meldung>)}
    <Karte titel={t("Geräte")}><Geraete s={s} /></Karte>
    <div class="zwei">
      <Karte titel={t("Datenverkehr, letzte Stunde")}><p class="hinweis">{live.an && letzter ? t("Jetzt: {0} von Geräten, {1} zum Partner", tempo(letzter.v[0]!), tempo(letzter.v[3]!)) : t("Verbindung wird aufgebaut …")}</p><Diagramm titel={t("Datenverkehr, letzte Stunde")} punkte={pv(live.p)} reihen={verkehr()} format={tempo} von={jetzt - 3600} bis={jetzt} schritt={10} /></Karte>
      <Karte titel={t("Speicherplatz, letzte Stunde")}><p class="hinweis">{letzter ? t("Jetzt: {0} eigene, {1} vom Partner, {2} frei", groesse(letzter.p[0]!), groesse(letzter.p[1]!), groesse(letzter.p[3]!)) : "…"}</p><Diagramm titel={t("Speicherplatz, letzte Stunde")} gestapelt punkte={live.p.map((x) => ({ t: x.t, v: x.p }))} reihen={platz()} format={groesse} von={jetzt - 3600} bis={jetzt} schritt={10} /></Karte>
      <Karte titel={t("Weiterleitung zum Partner")}>{!s.gekoppelt ? <p>{t("Noch nicht gekoppelt.")} <a href="#/assistent/partner">{t("Jetzt koppeln")}</a></p> : rueck > 0 ? <>{s.weiterleitung.map((f) => <progress max={f.gesamt} value={f.fertig} aria-label={t("Fortschritt")} />)}<p>{t("Noch {0} zu übertragen", groesse(rueck))}{rest > 0 && ", " + t("etwa {0}", dauer(rest))}</p></> : <Meldung stufe="gut">{t("Alles übertragen, kein Rückstand.")}</Meldung>}
        {s.partner.limit > 0 && <p class="hinweis">{t("Dein Platz beim Partner: {0} von {1} belegt.", groesse(s.partner.belegt), groesse(s.partner.limit))}</p>}</Karte>
      <Karte titel={t("Tunnel")}><p style="display:flex;gap:.5rem;align-items:center"><Zeichen stufe={!s.gekoppelt ? "offen" : frisch ? "gut" : "schlecht"} />{!s.gekoppelt ? t("Noch nicht gekoppelt.") : frisch ? t("Verbunden mit {0}", s.partner.name || s.partner.hostname) : t("Keine Verbindung zum Partner")}</p>
        <dl><dt>{t("Letzter Kontakt")}</dt><dd>{vor(s.tunnel.handshake, s.zeit)}</dd><dt>{t("Antwortzeit")}</dt><dd>{s.tunnel.latenz_ms >= 0 ? `${s.tunnel.latenz_ms} ms` : "–"}</dd><dt>{t("Adresse laut DNS")}</dt><dd>{s.tunnel.adresse || "–"}</dd><dt>{t("Sperre")}</dt><dd>{s.tunnel.firewall_ok ? t("aktiv, {0} fremde Pakete verworfen", zahl(s.tunnel.verworfen?.fremd_wg ?? 0)) : t("nicht aktiv")}</dd></dl></Karte>
      <Karte titel={t("Schutz der Kopien")}><dl>{s.repos.map((r) => <><dt>{r.name === "gemeinsam" ? t("Gemeinsames Repository") : r.name}</dt><dd>{t("Test-Wiederherstellung vom Partner: {0}", vor(r.testrestore, s.zeit))}<br />{t("Prüfung: {0}", vor(r.pruefung, s.zeit))}<br />{t("Aufgeräumt: {0}", vor(r.wartung, s.zeit))}</dd></>)}<dt>{t("Prüfsummen auf diesem Node")}</dt><dd>{vor(s.letzte_pruefung, s.zeit)}</dd></dl></Karte>
      <Karte titel={t("Zustand des Nodes")}><dl>{s.system.temperatur !== undefined && <><dt>{t("Temperatur")}</dt><dd>{s.system.temperatur} °C{s.system.temperatur > 75 && " – " + t("zu warm, bitte Kühlung prüfen")}</dd></>}{s.system.memtotal && <><dt>{t("Arbeitsspeicher")}</dt><dd>{t("{0} von {1} frei", groesse(s.system.memavailable!), groesse(s.system.memtotal))}</dd></>}<dt>{t("Datenträger")}</dt><dd>{s.speicher.eingerichtet ? t("{0} von {1} frei", groesse(s.speicher.frei), groesse(s.speicher.gesamt)) : t("nicht eingerichtet oder nicht eingehängt")}</dd><dt>{t("Version")}</dt><dd>{s.version}{s.partner.version && ` (${t("Partner: {0}", s.partner.version)})`}</dd></dl></Karte>
    </div></>;
}
function Geraete({ s }: { s: Status }) {
  if (!s.geraete.length) return <p>{t("Noch kein Gerät angemeldet.")} <a href="#/geraete/neu">{t("Gerät hinzufügen")}</a></p>;
  const g = s.zeit - s.warn_stunden * 3600; const st = (z: number): Stufe => z === 0 ? "offen" : z < g ? "schlecht" : "gut";
  const Z = ({ z }: { z: number }) => <span style="display:inline-flex;gap:.4rem;align-items:center" title={zeitpunkt(z)}><Zeichen stufe={st(z)} />{vor(z, s.zeit)}</span>;
  return <div class="rolle geraete"><table><thead><tr><th>{t("Gerät")}</th><th>{t("Auf eigenem Node")}</th><th>{t("Beim Partner")}</th><th>{t("Zuletzt gesehen")}</th><th>{t("Übertragen")}</th></tr></thead><tbody>{s.geraete.map((x) => <tr><td><a href={`#/geraete/${x.id}`}>{x.name}</a>{x.gesperrt && <> ({t("gesperrt")})</>}{x.verwaltung && <small class="hinweis">{t("Verwaltungsgerät")}</small>}</td><td><Z z={x.gesichert} /></td><td><Z z={x.beim_partner} /></td><td>{x.system === "android" ? "–" : vor(x.gesehen, s.zeit)}</td><td>{groesse(x.rein)}</td></tr>)}</tbody></table></div>;
}

function GeraeteSeite({ s, id, neu }: { s: Status; id?: string; neu: () => Promise<void> }) {
  const g = s.geraete.find((x) => x.id === id); const [name, setzeN] = useState<string | null>(null);
  if (id === "neu") return <div class="schmal"><h1>{t("Gerät hinzufügen")}</h1><Karte><NeuesGeraet s={s} /></Karte></div>;
  if (!g) return <><h1>{t("Geräte und Pläne")}</h1><Karte><Geraete s={s} /><div class="knoepfe"><a class="knopf haupt" href="#/geraete/neu">{t("Gerät hinzufügen")}</a></div></Karte>
    <Karte titel={t("Agent herunterladen")}><Downloads /></Karte>
    <Karte titel={t("Sicherungspläne")}><p class="hinweis">{t("Welche Ordner gesichert werden, legst du nur auf dem Gerät selbst fest. Der Node kennt keine Pfade und Dateinamen.")}</p><div class="rolle"><table><thead><tr><th>{t("Gerät")}</th><th>{t("Plan")}</th><th>{t("Täglich um")}</th><th>{t("Zuletzt")}</th><th>{t("Nächste Sicherung")}</th></tr></thead><tbody>{s.geraete.flatMap((x) => (x.plaene ?? []).map((p) => <tr><td>{x.name}</td><td>{p.name}</td><td>{p.zeit}</td><td>{vor(p.letzte, s.zeit)}</td><td>{p.naechste < s.zeit ? t("sobald das Gerät im Heimnetz ist") : zeitpunkt(p.naechste)}</td></tr>))}</tbody></table></div></Karte></>;
  const aendern = async (x: object) => { await api("PATCH", `/api/geraete/${g.id}`, x); await neu(); };
  return <div class="schmal"><p><a href="#/geraete">← {t("Geräte und Pläne")}</a></p><h1>{g.name}</h1>
    <Karte><dl><dt>{t("System")}</dt><dd>{g.system}{g.version && ` · ${g.version}`}</dd><dt>{t("Auf eigenem Node")}</dt><dd>{zeitpunkt(g.gesichert)}</dd><dt>{t("Beim Partner")}</dt><dd>{zeitpunkt(g.beim_partner)}</dd><dt>{t("Einrichtung")}</dt><dd>{g.eingerichtet ? t("abgeschlossen") : t("Notfallblatt noch nicht bestätigt")}</dd></dl>
      <div class="knoepfe">{g.system !== "android" && <Knopf haupt tu={() => api("POST", `/api/geraete/${g.id}/auftrag/sicherung`)} fertig={t("Auftrag erteilt")}>{t("Jetzt sichern")}</Knopf>}
        {g.verwaltung && <><Knopf tu={() => api("POST", `/api/geraete/${g.id}/auftrag/pruefung`)} fertig={t("Auftrag erteilt")}>{t("Repository prüfen")}</Knopf><Knopf tu={() => api("POST", `/api/geraete/${g.id}/auftrag/testrestore`)} fertig={t("Auftrag erteilt")}>{t("Wiederherstellung testen")}</Knopf><Knopf tu={() => api("POST", `/api/geraete/${g.id}/auftrag/wartung`)} fertig={t("Auftrag erteilt")}>{t("Aufräumen")}</Knopf></>}</div></Karte>
    <Karte titel={t("Verwaltung")}><Feld name="gname" titel={t("Name")} hilfe={t("Zur Anzeige in dieser Oberfläche.")} wert={name ?? g.name} setze={setzeN} />{name !== null && name !== g.name && <Knopf tu={() => aendern({ name })}>{t("Speichern")}</Knopf>}
      {g.system !== "android" && <label class="wahl"><input type="checkbox" checked={g.verwaltung} onChange={(e) => void aendern({ verwaltung: e.currentTarget.checked })} /><span><strong>{t("Verwaltungsgerät")}</strong><small class="hinweis">{t("Räumt alte Sicherungen auf, prüft das Repository und testet die Wiederherstellung. Wähle ein Gerät, das oft läuft und gut geschützt ist.")}</small></span></label>}
      <label class="wahl"><input type="checkbox" checked={g.gesperrt} onChange={(e) => void aendern({ gesperrt: e.currentTarget.checked })} /><span><strong>{t("Gesperrt")}</strong><small class="hinweis">{t("Bei Verlust oder Diebstahl. Das Gerät kommt sofort nicht mehr an die Sicherungen.")}</small></span></label>
      <div class="knoepfe"><Knopf tu={async () => { if (!confirm(t("Zugang von „{0}“ entfernen? Vorhandene Sicherungen bleiben erhalten.", g.name))) return; await api("DELETE", `/api/geraete/${g.id}`); location.hash = "#/geraete"; await neu(); }}>{t("Zugang entfernen")}</Knopf></div></Karte></div>;
}

// --- Verlauf
type Bericht = { id: number; name: string; art: string; plan: string; ok: number; code: string; text?: string; start: number; ende: number; gelesen: number; neu: number; gepackt: number };
const artName = () => ({ sicherung: t("Sicherung"), pruefung: t("Prüfung"), wartung: t("Aufräumen"), testrestore: t("Test-Wiederherstellung"), wiederherstellung: t("Wiederherstellung") } as Record<string, string>);
function Verlauf({ s }: { s: Status }) {
  const [tage, setzeT] = useState(1); const [eig, setzeEig] = useState<[string, string]>(["", ""]); const [ende, setzeEnde] = useState(() => Math.floor(Date.now() / 1000));
  const [von, bis] = tage ? [ende - tage * 86400, ende] : [Date.parse(eig[0]) / 1000 || ende - 86400, (Date.parse(eig[1]) / 1000 || ende) + 0];
  const q = `von=${Math.floor(von)}&bis=${Math.floor(bis)}`;
  const { d, laedt } = useDaten<{ schritt: number; reihen: Record<string, [number, number][]> }>(`/api/verlauf?${q}`); const b = useDaten<Bericht[]>(`/api/berichte?${q}`);
  const reihe = (n: string[]) => { const z = new Map<number, number[]>(); n.forEach((r, i) => (d?.reihen[r] ?? []).forEach(([x, w]) => { if (!z.has(x)) z.set(x, n.map(() => 0)); z.get(x)![i] = w; })); return [...z].sort((a, c) => a[0] - c[0]).map(([x, v]) => ({ t: x, v })); };
  const lauf = b.d ?? []; const sich = lauf.filter((x) => x.art === "sicherung" && x.ok); const sum = (f: (x: Bericht) => number) => sich.reduce((a, x) => a + f(x), 0); const gel = sum((x) => x.gelesen), pack = sum((x) => x.gepackt), roh = sum((x) => x.neu);
  const stunden = d?.schritt === 3600 ? 3600 : d?.schritt === 60 ? 60 : 10;
  return <><h1>{t("Verlauf")}</h1><div class="leiste">{([[1, t("24 Stunden")], [7, t("7 Tage")], [30, t("30 Tage")], [365, t("1 Jahr")], [0, t("Eigener Zeitraum")]] as [number, string][]).map(([n, x]) => <button type="button" aria-pressed={tage === n} onClick={() => { setzeEnde(Math.floor(Date.now() / 1000)); setzeT(n); }}>{x}</button>)}
    {!tage && <><label>{t("Von")}<input type="datetime-local" value={eig[0]} onInput={(e) => setzeEig([e.currentTarget.value, eig[1]])} /></label><label>{t("Bis")}<input type="datetime-local" value={eig[1]} onInput={(e) => setzeEig([eig[0], e.currentTarget.value])} /></label></>}<a class="knopf" href={`/api/verlauf.csv?${q}`}>{t("Als CSV speichern")}</a></div>
    <div class={laedt ? "laden" : ""}>
      <Karte titel={t("Datenverkehr")}><Diagramm titel={t("Datenverkehr")} punkte={reihe(["geraete_rein", "tunnel_rein", "tunnel_raus"])} reihen={verkehr()} format={tempo} von={von} bis={bis} schritt={d?.schritt ?? 60} /></Karte>
      <Karte titel={t("Speicherplatz")}><Diagramm titel={t("Speicherplatz")} gestapelt punkte={reihe(["eigene", "gast", "rueckfall", "frei"])} reihen={platz()} format={groesse} von={von} bis={bis} schritt={d?.schritt ?? 60} /></Karte>
      <div class="zwei"><Karte titel={t("Je Gerät")}><div class="rolle"><table><thead><tr><th>{t("Gerät")}</th><th>{t("Im Zeitraum übertragen")}</th><th>{t("Neu gespeichert")}</th></tr></thead><tbody>{s.geraete.map((g) => <tr><td>{g.name}</td><td>{groesse((d?.reihen["g:" + g.id] ?? []).reduce((a, [, w]) => a + w * Math.max(60, stunden), 0))}</td><td>{groesse(sich.filter((x) => x.name === g.name).reduce((a, x) => a + x.gepackt, 0))}</td></tr>)}</tbody></table></div></Karte>
        <Karte titel={t("Ersparnis")}><p>{gel ? t("Gelesen {0}, davon neu {1}, gespeichert {2}.", groesse(gel), groesse(roh), groesse(pack)) : t("Keine Sicherung in diesem Zeitraum.")}</p>{gel > 0 && <p class="hinweis">{t("Unveränderte und doppelte Daten sowie die Kompression sparen {0} %.", zahl(Math.max(0, 100 - (pack / gel) * 100), 1))}</p>}</Karte></div>
      <Karte titel={t("Aufgaben")}>{lauf.length ? <div class="rolle"><table><thead><tr><th>{t("Zeit")}</th><th>{t("Gerät")}</th><th>{t("Aufgabe")}</th><th>{t("Ergebnis")}</th><th>{t("Dauer")}</th><th>{t("Neu gespeichert")}</th></tr></thead><tbody>{lauf.slice(0, 200).map((x) => <tr><td>{zeitpunkt(x.start)}</td><td>{x.name}</td><td>{artName()[x.art]}{x.plan && ` „${x.plan}“`}</td><td><Zeichen stufe={x.ok ? "gut" : "schlecht"} /> {x.ok ? t("erfolgreich") : ts(x.text ?? x.code)}</td><td>{dauer(x.ende - x.start)}</td><td>{x.gepackt ? groesse(x.gepackt) : "–"}</td></tr>)}</tbody></table></div> : <p class="leer">{t("Keine Aufgaben in diesem Zeitraum.")}</p>}</Karte>
    </div></>;
}

// --- Wiederherstellen, Protokoll, Einstellungen
const Wieder = () => <div class="schmal"><h1>{t("Wiederherstellen")}</h1><Karte><p>{t("Dieser Node kann deine Sicherungen nicht lesen. Dateien stellst du deshalb auf deinem Gerät wieder her.")}</p><h3>Windows</h3><p>{t("Im Startmenü „TandemBackup“ öffnen und „Wiederherstellen“ wählen.")}</p><h3>Linux, Proxmox VE</h3><p>{t("Auf dem Gerät ausführen. STAND ist die Kennung aus der ersten Liste:")}</p><pre>{"sudo tandembackup-agent staende\nsudo tandembackup-agent dateien STAND /home\nsudo tandembackup-agent wiederherstellen STAND --ziel /tmp/zurueck /home/bilder"}</pre><h3>Android</h3><p>{t("In ResticDroid einen Snapshot öffnen und die Dateien herunterladen.")}</p></Karte>
  <Karte titel={t("Das Gerät ist verloren oder defekt")}><ol><li>{t("Unter „Geräte“ das alte Gerät sperren und einen neuen Kopplungscode erzeugen.")}</li><li>{t("Den Agent auf dem neuen Gerät installieren und mit dem Code koppeln.")}</li><li>{t("„Vorhandenem Repository beitreten“ wählen und das Passwort vom Notfallblatt eingeben.")}</li></ol></Karte>
  <Karte titel={t("Dieser Node ist ausgefallen")}><p>{t("Hole den Datenträger deines Tandempartners oder eine Kopie davon. Mit dem Passwort vom Notfallblatt liest ihn das normale Programm restic, ganz ohne diese Software. Die Befehle stehen auf dem Notfallblatt.")}</p></Karte></div>;

function Protokoll() {
  const [nur, setze] = useState(false); const { d } = useDaten<{ id: number; zeit: number; stufe: string; text: string }[]>("/api/ereignisse" + (nur ? "?nur=warnungen" : ""), 10000); const l = d ?? [];
  return <><h1>{t("Protokoll")}</h1><Karte><label class="wahl"><input type="checkbox" checked={nur} onChange={(e) => setze(e.currentTarget.checked)} />{t("Nur Warnungen und Fehler")}</label>{l.length ? <div class="rolle"><table><tbody>{l.map((x) => <tr key={x.id}><td style="white-space:nowrap">{zeitpunkt(x.zeit)}</td><td><Zeichen stufe={alsStufe(x.stufe)} /></td><td>{ts(x.text)}</td></tr>)}</tbody></table></div> : <p class="leer">{t("Keine Einträge.")}</p>}</Karte></>;
}

function Einstellungen({ s, neu, totp }: { s: Status; neu: () => Promise<void>; totp: boolean }) {
  const w = useWerte(); const [alt, setzeAlt] = useState(""); const [np, setzeNp] = useState(""); const [tot, setzeTot] = useState<{ geheimnis: string; bild: string } | null>(null); const [c, setzeC] = useState(""); const [an, setzeAn] = useState(totp); const [kp, setzeKp] = useState("");
  if (!w.bereit) return null; const F = (n: string, titel: string, hilfe: string, zahlfeld = true) => <Feld {...w.feld(n, zahlfeld)} titel={titel} hilfe={hilfe} />;
  return <><h1>{t("Einstellungen")}</h1><Stand w={w} /><div class="zwei">
    <Karte titel={t("Aufbewahrung")}>{F("aufbewahrung", t("Alle Sicherungen behalten für"), t("Zum Beispiel 1y für ein Jahr, 6m für sechs Monate, 90d für 90 Tage. Ältere werden beim Aufräumen gelöscht."), false)}{F("rueckfall_tage", t("Rückfallstand behalten (Tage)"), t("So lange lässt sich das Aufräumen rückgängig machen, falls ein Gerät dabei Schaden angerichtet hat."))}{F("wartung_tage", t("Aufräumen alle … Tage"), t("Währenddessen pausieren Sicherungen und Weiterleitung."))}{F("wartung_stunde", t("Uhrzeit für Aufräumen und Prüfung (Stunde)"), t("0 bis 23. Verpasste Termine werden nachgeholt."))}</Karte>
    <Karte titel={t("Platz und Bandbreite")}>{F("gast_limit_gb", t("Platz für den Partner (GB)"), t("Ist er aufgebraucht, nimmt dieser Node nichts Neues an. Beide werden ab 90 % gewarnt."))}{F("bandbreite_tag", t("Senden tagsüber höchstens (KiB/s)"), t("0 bedeutet unbegrenzt."))}{F("tag_von", t("Tag beginnt um (Stunde)"), t("0 bis 23."))}{F("tag_bis", t("Tag endet um (Stunde)"), t("0 bis 23."))}{F("bandbreite_nacht", t("Senden nachts höchstens (KiB/s)"), t("0 bedeutet unbegrenzt."))}</Karte>
    <Karte titel={t("Benachrichtigungen")}>{F("warn_stunden", t("Warnen, wenn eine Sicherung ausbleibt (Stunden)"), t("72 Stunden passen für Geräte, die auch einmal übers Wochenende aus sind."))}{F("gotify_url", t("Gotify: Server"), t("Zum Beispiel https://gotify.example.com. Meldungen enthalten Gerätenamen, aber keine Pfade oder Dateinamen. Leer lassen für kein Gotify."), false)}<Feld {...w.feld("gotify_token")} typ="password" titel={t("Gotify: App-Token")} hilfe={t("In Gotify unter „Apps“ eine Anwendung anlegen und ihren Token kopieren.")} />{F("smtp_server", t("E-Mail: Server und Port"), t("Zum Beispiel smtp.example.com:587. Leer lassen für keine E-Mails."), false)}{F("smtp_nutzer", t("E-Mail: Benutzername"), t("Meist die vollständige Adresse."), false)}<Feld {...w.feld("smtp_passwort")} typ="password" titel={t("E-Mail: Passwort")} hilfe={t("Verwende ein App-Passwort, falls dein Anbieter das unterstützt.")} />{F("mail_von", t("Absender"), t("Eigene E-Mail-Adresse."), false)}{F("mail_an", t("Empfänger"), t("Hierhin gehen Warnungen."), false)}<Pruefung was="benachrichtigung" w={w} titel={t("Testnachricht senden")} /></Karte>
    <Karte titel={t("IONOS und Domain")}>{s.gekoppelt && <Meldung stufe="warn">{t("Änderst du die Adresse, muss dein Tandempartner sie bei sich unter Einstellungen, Partner ebenfalls ändern. Trage neue Adressen auch auf deinen Geräten ein, im Agent auf der Startseite.")}</Meldung>}<Ionos w={w} /></Karte>
    <Karte titel={t("Zertifikat")}><Zertifikat w={w} /></Karte>
    <Karte titel="WireGuard">{s.gekoppelt && <Meldung stufe="warn">{t("Änderst du den Port, muss dein Tandempartner ihn bei sich unter Einstellungen, Partner ebenfalls ändern.")}</Meldung>}<WireGuard w={w} /></Karte>
    <Karte titel={t("Partner")}>{s.gekoppelt && <>{F("peer_name", t("Name des Partners"), t("So heißt der Node deines Tandempartners in dieser Oberfläche."), false)}{F("peer_hostname", t("Adresse des Partners"), t("Nur ändern, wenn dein Tandempartner bei sich eine neue Adresse eingetragen hat."), false)}{F("peer_port", t("UDP-Port des Partners"), t("Nur ändern, wenn dein Tandempartner bei sich einen neuen Port eingetragen hat."))}<Stand w={w} /></>}<Kopplung s={s} neu={neu} /></Karte>
    <Karte titel={t("Speicher")}><Speicher s={s} neu={neu} /></Karte>
    <Karte titel={t("Zugang")}><Feld name="alt" typ="password" titel={t("Bisheriges Passwort")} hilfe="" wert={alt} setze={setzeAlt} auto="current-password" /><Feld name="np" typ="password" titel={t("Neues Passwort")} hilfe={t("Mindestens 12 Zeichen. Alle anderen Sitzungen werden abgemeldet.")} wert={np} setze={setzeNp} auto="new-password" /><Knopf tu={async () => { const r = await api("POST", "/api/passwort", { Alt: alt, Neu: np }); setzeKopf({ "X-CSRF": r.csrf }); setzeAlt(""); setzeNp(""); }} fertig={t("Geändert")}>{t("Passwort ändern")}</Knopf>
      <h3>{t("Zweiter Faktor")}</h3>{an ? <><Meldung stufe="gut">{t("Der zweite Faktor ist aktiv.")}</Meldung><Knopf tu={async () => { await api("POST", "/api/totp", { Aus: true }); setzeAn(false); }}>{t("Abschalten")}</Knopf></> : tot ? <><p>{t("Mit einer Authenticator-App scannen und den angezeigten Code eingeben.")}</p><img class="qr" style="max-width:14rem" src={tot.bild} alt={t("QR-Code für die Authenticator-App")} /><p><code>{tot.geheimnis}</code></p><Feld name="tc" titel={t("Code")} hilfe="" wert={c} setze={setzeC} /><Knopf haupt tu={async () => { await api("POST", "/api/totp", { Code: c }); setzeAn(true); setzeTot(null); }}>{t("Bestätigen")}</Knopf></> : <><p class="hinweis">{t("Schützt zusätzlich mit einem Code vom Handy.")}</p><Knopf tu={async () => { const r = await api("POST", "/api/totp", {}); setzeTot({ geheimnis: r.geheimnis, bild: URL.createObjectURL(await api<Blob>("POST", "/api/qr", { Text: r.url })) }); }}>{t("Einrichten")}</Knopf></>}</Karte>
    <Karte titel={t("Konfiguration sichern")}><p>{t("Mit dieser Datei lässt sich ein defekter Node ersetzen, auch durch ein anderes Modell. Sie ist mit dem Passwort verschlüsselt, das du hier wählst.")}</p><p>{t("Der WireGuard-Schlüssel ist nicht enthalten. Ohne ihn musst du nach dem Ersetzen neu koppeln. So sicherst du ihn, auf dem Node im Ordner der Installation:")}</p><pre>sudo docker compose cp netz:/state/private.key ./private.key</pre><p>{t("Bewahre beide Dateien sicher und nicht auf dem Node auf. Der Schlüssel ist nicht verschlüsselt.")}</p><Feld name="kp" typ="password" titel={t("Passwort für die Datei")} hilfe={t("Mindestens 12 Zeichen. Bitte aufschreiben.")} wert={kp} setze={setzeKp} auto="new-password" /><Knopf tu={async () => herunterladen("tandembackup-konfiguration.age", await api<Blob>("POST", "/api/konfig/export", { Passwort: kp }))}>{t("Datei speichern")}</Knopf></Karte>
    <Karte titel={t("Wartung")}><div class="knoepfe"><Knopf tu={async () => { await api("POST", "/api/jetzt/pruefen"); await neu(); }} fertig={t("Keine Schäden")}>{t("Alle Prüfsummen jetzt prüfen")}</Knopf><Knopf tu={() => api("POST", "/api/jetzt/weiterleiten")} fertig={t("Angestoßen")}>{t("Jetzt zum Partner übertragen")}</Knopf></div><label class="wahl"><input type="checkbox" checked={!!w.wert("update_hinweis")} onChange={(e) => w.setze("update_hinweis", e.currentTarget.checked)} /><span>{t("Auf neue Versionen hinweisen")}<small class="hinweis">{t("Fragt einmal am Tag bei GitHub nach. Es werden keine Daten über dich gesendet.")}</small></span></label><p><a href="#/assistent/speicher">{t("Einrichtung erneut öffnen")}</a></p><p class="hinweis">{t("Version")} {s.version}</p></Karte>
  </div></>;
}

function App() {
  const [ich, setzeIch] = useState<{ angemeldet: boolean; csrf: string; neu: boolean; totp: boolean } | null>(null); const [f, setzeF] = useState("");
  const lade = async () => { try { const i = await api("GET", "/api/ich"); setzeKopf({ "X-CSRF": i.csrf }); setzeIch(i); } catch (e) { setzeF((e as Error).message); } };
  useEffect(() => { void lade(); addEventListener("abgemeldet", lade); return () => removeEventListener("abgemeldet", lade); }, []);
  if (f) return <main class="schmal"><Meldung stufe="schlecht">{f}</Meldung></main>;
  if (!ich) return null;
  if (!ich.angemeldet) return <Anmelden neu={ich.neu} totp={ich.totp} fertig={lade} />;
  return <Innen totp={ich.totp} ab={async () => { await api("POST", "/api/abmelden"); await lade(); }} />;
}
function Innen({ totp, ab }: { totp: boolean; ab: () => Promise<void> }) {
  const [seite = "", unter] = useWeg(); const { d: s, fehler, neu } = useDaten<Status>("/api/status", 4000);
  useEffect(() => { if (s && !s.assistent_fertig && !location.hash) location.hash = "#/assistent"; }, [!s]);
  const wege: [string, string][] = [["", t("Übersicht")], ["geraete", t("Geräte")], ["verlauf", t("Verlauf")], ["partner", t("Partner")], ["wieder", t("Wiederherstellen")], ["protokoll", t("Protokoll")], ["einstellungen", t("Einstellungen")]];
  return <><Kopf titel="TandemBackup" wege={wege} aktiv={seite}><button type="button" class="klein" onClick={() => void ab()}>{t("Abmelden")}</button></Kopf><main>{fehler && <Meldung stufe="schlecht">{fehler}</Meldung>}{!s ? <p class="leer">{t("Wird geladen …")}</p>
    : seite === "assistent" ? <Assistent s={s} schritt={unter} neu={neu} /> : seite === "geraete" ? <GeraeteSeite key={unter} s={s} id={unter} neu={neu} /> : seite === "verlauf" ? <Verlauf s={s} />
    : seite === "partner" ? <div class="schmal"><h1>{t("Partner")}</h1><Karte><Kopplung s={s} neu={neu} /></Karte><Karte titel={t("Platz auf diesem Node")}><p>{t("{0} von {1} belegt", groesse(s.partner.gast_belegt), groesse(s.partner.gast_limit))}</p><progress max={s.partner.gast_limit || 1} value={s.partner.gast_belegt} aria-label={t("Belegt")} /><p class="hinweis">{t("Du siehst nur die Größe. Inhalte, Geräte und Dateinamen deines Tandempartners bleiben verborgen.")}</p></Karte></div>
    : seite === "wieder" ? <Wieder /> : seite === "protokoll" ? <Protokoll /> : seite === "einstellungen" ? <Einstellungen s={s} neu={neu} totp={totp} /> : <Uebersicht s={s} neu={neu} />}</main></>;
}
render(<App />, document.getElementById("app")!);
