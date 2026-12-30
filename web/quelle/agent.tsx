// Lokale Oberfläche des Agents. Nur sie zeigt Pfade und Dateinamen.
import { render } from "preact";
import { useEffect, useState } from "preact/hooks";
import { api, Feld, groesse, Karte, Knopf, Kopf, Meldung, setzeKopf, t, ts, useDaten, useWeg, vor, zahl, Zeichen, zeitpunkt } from "./gemein";

type Plan = { name: string; art: string; pfade: string[] | null; ausschluesse: string[] | null; gaeste: string[] | null; zeit: string; aktiv: boolean };
type Zustand = {
  version: string; system: string; name: string; host: string; gekoppelt: boolean; gemeinsam: boolean; repo: string; repo_bereit: boolean; bestaetigt: boolean; verwaltung: boolean; behalten: string; plaene: Plan[]; letzte: Record<string, number>;
  lauf: { aktiv: boolean; was: string; anteil: number; details: string }; protokoll: { zeit: number; ok: boolean; text: string }[]; kontakt: number; node_fehler: string;
};
type Snap = { id: string; time: string; hostname: string; paths: string[]; summary?: { total_bytes_processed: number; total_files_processed: number } };
type Datei = { name: string; path: string; type: string; size: number; mtime: string };
type Quelle = "r" | "b";

function Einrichten({ z, neu }: { z: Zustand; neu: () => Promise<void> }) {
  const [host, setzeH] = useState(z.host); const [ip, setzeI] = useState(""); const [code, setzeC] = useState(""); const [name, setzeN] = useState(z.name); const [pw, setzeP] = useState(""); const [weg, setzeW] = useState<"" | "neu" | "bei">(""); const [pc, setzePc] = useState("");
  const nr = !z.gekoppelt ? 0 : !z.repo_bereit ? 1 : 2;
  return <div class="schmal"><h1>{t("Dieses Gerät einrichten")}</h1><ol class="schritte">{[t("Koppeln"), t("Repository"), t("Notfallblatt")].map((n, i) => <li><a aria-current={i === nr ? "step" : undefined}><Zeichen stufe={i < nr ? "gut" : "offen"} />{n}</a></li>)}</ol><Karte>
    {nr === 0 && <><p>{t("Erzeuge auf deinem Node unter „Geräte“ einen Kopplungscode und trage ihn hier ein.")}</p>
      <Feld name="host" titel={t("Adresse des Nodes")} hilfe={t("Steht neben dem Kopplungscode.")} platz="node.example.com:8443" wert={host} setze={setzeH} />
      <Feld name="code" titel={t("Kopplungscode")} hilfe={t("Einmal gültig, 15 Minuten lang.")} platz="ABCDE-FGHJK" wert={code} setze={setzeC} />
      <Feld name="name" titel={t("Name dieses Geräts")} hilfe={t("Unter diesem Namen erscheint es auf dem Node.")} wert={name} setze={setzeN} />
      <details><summary>{t("Der Name wird nicht gefunden?")}</summary><Feld name="ip" titel={t("IP-Adresse des Nodes im Heimnetz")} hilfe={t("Nur nötig, wenn dein Router den Namen im Heimnetz nicht auflöst. Danach merkt sich der Agent die Adresse selbst.")} platz="192.168.178.20" wert={ip} setze={setzeI} /></details>
      <div class="knoepfe"><Knopf haupt tu={async () => { await api("POST", "/api/koppeln", { Host: host, IP: ip, Code: code, Name: name }); await neu(); }}>{t("Koppeln")}</Knopf></div></>}
    {nr === 1 && <><p>{t("Das Passwort deiner Sicherungen entsteht auf diesem Gerät und verlässt es nicht. Auch der Node kennt es nicht.")}</p>
      <label class="wahl"><input type="radio" name="w" checked={weg === "neu"} onChange={() => setzeW("neu")} /><span><strong>{t("Neues Repository anlegen")}</strong><small class="hinweis">{t("Für das erste Gerät im Haushalt oder bei eigenem Repository.")}</small></span></label>
      <label class="wahl"><input type="radio" name="w" checked={weg === "bei"} onChange={() => setzeW("bei")} /><span><strong>{t("Vorhandenem Repository beitreten")}</strong><small class="hinweis">{t("Für jedes weitere Gerät und nach einem Gerätewechsel. Das Passwort steht auf dem Notfallblatt.")}</small></span></label>
      {weg === "bei" && <Feld name="pw" typ="password" titel={t("Passwort vom Notfallblatt")} hilfe={t("Mit Bindestrichen, so wie es gedruckt ist.")} wert={pw} setze={setzeP} />}
      <div class="knoepfe"><Knopf haupt gesperrt={!weg || (weg === "bei" && !pw)} tu={async () => { await api("POST", "/api/einrichten", { Passwort: weg === "bei" ? pw : "" }); await neu(); }}>{t("Weiter")}</Knopf></div></>}
    {nr === 2 && <><Meldung stufe="warn"><strong>{t("Ohne dieses Passwort sind die Daten endgültig verloren.")}</strong> {t("Niemand kann es zurücksetzen.")}</Meldung>
      <p>{t("Drucke das Notfallblatt zweimal aus und bewahre es getrennt von deinen Geräten auf.")}</p><div class="knoepfe"><a class="knopf haupt" href="/api/notfallblatt" target="_blank" rel="noreferrer">{t("Notfallblatt öffnen und drucken")}</a></div>
      <Feld name="pc" titel={t("Prüfcode")} hilfe={t("Sechs Ziffern unten auf dem gedruckten Blatt. Gib sie ein, wenn es sicher abgelegt ist.")} wert={pc} setze={setzePc} /><div class="knoepfe"><Knopf haupt tu={async () => { await api("POST", "/api/bestaetigen", { Code: pc }); await neu(); location.hash = "#/plaene"; }}>{t("Sicher abgelegt")}</Knopf></div></>}
  </Karte></div>;
}

const Lauf = ({ z }: { z: Zustand }) => z.lauf.aktiv ? <Karte><p><strong>{z.lauf.was}</strong> {z.lauf.details}</p><progress max={1} value={z.lauf.anteil || undefined} aria-label={t("Fortschritt")} /><p class="hinweis">{z.lauf.anteil ? `${zahl(z.lauf.anteil * 100)} %` : t("läuft …")}</p></Karte> : null;

function Start({ z, neu }: { z: Zustand; neu: () => Promise<void> }) {
  const [host, setzeH] = useState(z.host);
  const akt = z.plaene.filter((p) => p.aktiv); const letzte = z.protokoll.at(-1);
  return <><h1>{z.name}</h1><Karte><div class="ampel"><Zeichen stufe={z.node_fehler ? "schlecht" : akt.length ? "gut" : "warn"} /><span>{z.node_fehler ? t("Der Node ist gerade nicht erreichbar.") : akt.length ? t("Bereit. Sicherungen laufen automatisch.") : t("Noch kein Sicherungsplan angelegt.")}</span></div>{z.node_fehler && <p class="hinweis">{t("Bist du im Heimnetz? Verpasste Sicherungen werden automatisch nachgeholt.")}<br />{z.node_fehler}</p>}
    <div class="knoepfe">{akt.length ? <Knopf haupt gesperrt={z.lauf.aktiv} tu={() => api("POST", "/api/jetzt/sicherung")} fertig={t("Gestartet")}>{t("Jetzt sichern")}</Knopf> : <a class="knopf haupt" href="#/plaene">{t("Plan anlegen")}</a>}<a class="knopf" href="#/wieder">{t("Dateien wiederherstellen")}</a><a class="knopf" href="/api/notfallblatt" target="_blank" rel="noreferrer">{t("Notfallblatt")}</a></div></Karte><Lauf z={z} />
    {letzte && !letzte.ok && <Meldung stufe="schlecht">{ts(letzte.text)}</Meldung>}
    <Karte titel={t("Pläne")}>{akt.length ? <table><tbody>{akt.map((p) => <tr><td>{p.name}</td><td>{t("täglich um {0}", p.zeit)}</td><td>{t("zuletzt {0}", vor(z.letzte?.[p.name] ?? 0))}</td></tr>)}</tbody></table> : <p>{t("Lege fest, welche Ordner gesichert werden.")}</p>}</Karte>
    <Karte titel={t("Verbindung zum Node")}><Feld name="host" titel={t("Adresse des Nodes")} hilfe={t("Nur ändern, wenn der Node eine neue Adresse bekommen hat. Sie wird vor dem Speichern geprüft.")} wert={host} setze={setzeH} /><Knopf gesperrt={!host || host === z.host} tu={async () => { await api("POST", "/api/node", { Host: host }); await neu(); }}>{t("Adresse ändern")}</Knopf></Karte>
    {z.verwaltung && <Karte titel={t("Verwaltungsgerät")}><p class="hinweis">{t("Dieses Gerät räumt auf (behalten: {0}), prüft das Repository und testet die Kopie beim Partner.", z.behalten)}</p><div class="knoepfe"><Knopf tu={() => api("POST", "/api/jetzt/pruefung")} fertig={t("Gestartet")}>{t("Repository prüfen")}</Knopf><Knopf tu={() => api("POST", "/api/jetzt/testrestore")} fertig={t("Gestartet")}>{t("Kopie beim Partner testen")}</Knopf><Knopf tu={() => api("POST", "/api/jetzt/wartung")} fertig={t("Gestartet")}>{t("Aufräumen")}</Knopf></div>
      {z.protokoll.some((p) => !p.ok && /Snapshots mit auffälligem Datum|ungewöhnlich viele|Bekannte Snapshots fehlen/.test(p.text)) && <><Meldung stufe="warn">{t("Beim letzten Aufräumen gab es Auffälligkeiten. Prüfe zuerst, ob alle Geräte sauber sind. Gib sie nur frei, wenn du die Ursache kennst.")}</Meldung><Knopf tu={async () => { if (confirm(t("Auffälligkeiten geprüft und als harmlos eingestuft?"))) await api("POST", "/api/akzeptieren"); }}>{t("Auffälligkeiten freigeben")}</Knopf></>}</Karte>}</>;
}

function Ordnerwahl({ setze }: { setze: (p: string) => void }) {
  const [p, setzeP] = useState(""); const { d, fehler } = useDaten<{ pfad: string; eltern?: string; ordner: string[] }>(`/api/ordner?pfad=${encodeURIComponent(p)}`);
  return <><p class="pfad"><code>{p || t("Datenträger")}</code>{p && <><button type="button" onClick={() => setzeP(d?.eltern === p ? "" : d?.eltern ?? "")}>↑ {t("Eine Ebene höher")}</button><button type="button" onClick={() => setze(p)}><strong>+ {t("Diesen Ordner sichern")}</strong></button></>}</p>{fehler && <Meldung stufe="schlecht">{fehler}</Meldung>}
    <div class="dateien" style="max-height:15rem">{(d?.ordner ?? []).map((o) => <div key={o}><button type="button" class="name ordner" onClick={() => setzeP(o)}>{o.split(/[\\/]/).filter(Boolean).pop() ?? o}</button><button type="button" onClick={() => setze(o)} aria-label={t("{0} sichern", o)}>+ {t("sichern")}</button></div>)}</div></>;
}
function Plaene({ z, neu }: { z: Zustand; neu: () => Promise<void> }) {
  const [b, setzeB] = useState<{ i: number; p: Plan } | null>(null); const pve = useDaten<{ pve: boolean; gaeste?: { id: string; name: string; typ: string }[] }>("/api/pve");
  const sp = async (l: Plan[]) => { await api("PUT", "/api/plaene", l); await neu(); setzeB(null); };
  if (!b) return <><h1>{t("Sicherungspläne")}</h1>{z.plaene.map((p, i) => <Karte titel={p.name}><p>{p.aktiv ? t("täglich um {0}", p.zeit) : t("ausgeschaltet")} · {p.art === "proxmox" ? t("VMs und Container") : (p.pfade ?? []).join(", ")}</p><div class="knoepfe"><button type="button" onClick={() => setzeB({ i, p })}>{t("Bearbeiten")}</button><Knopf tu={async () => { if (confirm(t("Plan „{0}“ löschen? Vorhandene Sicherungen bleiben erhalten.", p.name))) await sp(z.plaene.filter((_, n) => n !== i)); }}>{t("Löschen")}</Knopf></div></Karte>)}
    <div class="knoepfe"><button type="button" class="haupt" onClick={() => setzeB({ i: z.plaene.length, p: { name: z.plaene.length ? "" : t("Dokumente"), art: "dateien", pfade: [], ausschluesse: [], gaeste: [], zeit: "20:00", aktiv: true } })}>{t("Neuer Plan für Ordner")}</button>{pve.d?.pve && <button type="button" onClick={() => setzeB({ i: z.plaene.length, p: { name: "VMs", art: "proxmox", pfade: [], ausschluesse: [], gaeste: [], zeit: "02:00", aktiv: true } })}>{t("Neuer Plan für VMs")}</button>}</div></>;
  const p = b.p, s = (x: Partial<Plan>) => setzeB({ ...b, p: { ...p, ...x } }), pf = p.pfade ?? [], ga = p.gaeste ?? [];
  return <div class="schmal"><h1>{p.name || t("Neuer Plan")}</h1><Karte>
    <Feld name="pn" titel={t("Name")} hilfe={t("Diesen Namen sieht auch dein Node. Schreibe nichts Vertrauliches hinein.")} wert={p.name} setze={(name) => s({ name })} /><Feld name="pz" typ="time" titel={t("Täglich um")} hilfe={t("Ist das Gerät dann aus oder unterwegs, wird die Sicherung nachgeholt.")} wert={p.zeit} setze={(zeit) => s({ zeit })} />
    {p.art === "dateien" ? <><h3>{t("Gesicherte Ordner")}</h3>{pf.length ? <ul>{pf.map((x) => <li><code>{x}</code> <button type="button" class="klein" aria-label={t("{0} entfernen", x)} onClick={() => s({ pfade: pf.filter((y) => y !== x) })}>✕</button></li>)}</ul> : <p class="hinweis">{t("Noch keiner gewählt.")}</p>}<Ordnerwahl setze={(x) => { if (!pf.includes(x)) s({ pfade: [...pf, x] }); }} />
      <div class="feld"><label for="aus">{t("Ausnahmen")}</label><small>{t("Eine je Zeile, zum Beispiel *.tmp oder node_modules.")}</small><textarea id="aus" rows={3} value={(p.ausschluesse ?? []).join("\n")} onInput={(e) => s({ ausschluesse: e.currentTarget.value.split("\n") })} /></div></>
      : <><h3>{t("VMs und Container")}</h3><p class="hinweis">{t("Ohne Auswahl werden alle gesichert, auch künftige. Die Konfiguration des Hosts ist immer dabei. Jede VM wird dabei vollständig gelesen.")}</p>{(pve.d?.gaeste ?? []).map((g) => <label class="wahl"><input type="checkbox" checked={ga.includes(g.id)} onChange={(e) => s({ gaeste: e.currentTarget.checked ? [...ga, g.id] : ga.filter((x) => x !== g.id) })} />{g.id} {g.name} ({g.typ})</label>)}</>}
    <label class="wahl"><input type="checkbox" checked={p.aktiv} onChange={(e) => s({ aktiv: e.currentTarget.checked })} />{t("Eingeschaltet")}</label>
    <div class="knoepfe"><Knopf haupt tu={() => sp(Object.assign([...z.plaene], { [b.i]: p }))}>{t("Speichern")}</Knopf><button type="button" onClick={() => setzeB(null)}>{t("Abbrechen")}</button></div></Karte></div>;
}

function Wieder({ z }: { z: Zustand }) {
  const [q, setzeQ] = useState<Quelle>("r"); const [sn, setzeS] = useState<Snap | null>(null); const l = useDaten<Snap[]>(`/api/snapshots?quelle=${q}`);
  if (sn) return <Baum z={z} q={q} s={sn} zurueck={() => setzeS(null)} />;
  return <><h1>{t("Dateien wiederherstellen")}</h1><Lauf z={z} /><Karte><fieldset style="border:0;padding:0;margin:0"><legend><strong>{t("Woher?")}</strong></legend><label class="wahl"><input type="radio" name="q" checked={q === "r"} onChange={() => setzeQ("r")} />{t("Eigener Node (schnell)")}</label><label class="wahl"><input type="radio" name="q" checked={q === "b"} onChange={() => setzeQ("b")} />{t("Kopie beim Partner (falls die eigene fehlt oder beschädigt ist)")}</label></fieldset></Karte>
    <Karte titel={t("Stand wählen")}>{l.fehler ? <Meldung stufe="schlecht">{l.fehler}</Meldung> : !l.d ? <p class="leer">{t("Wird geladen …")}</p> : !l.d.length ? <p class="leer">{t("Noch keine Sicherung vorhanden.")}</p> : <div class="rolle"><table><thead><tr><th>{t("Zeit")}</th><th>{t("Gerät")}</th><th>{t("Inhalt")}</th><th>{t("Größe")}</th><th /></tr></thead><tbody>{[...l.d].sort((a, b) => b.time.localeCompare(a.time)).map((x) => <tr key={x.id}><td>{zeitpunkt(Date.parse(x.time) / 1000)}</td><td>{x.hostname}</td><td>{x.paths.join(", ")}</td><td>{x.summary ? groesse(x.summary.total_bytes_processed) : "–"}</td><td><button type="button" class="klein" onClick={() => setzeS(x)}>{t("Öffnen")}</button></td></tr>)}</tbody></table></div>}</Karte></>;
}
function Baum({ z, q, s, zurueck }: { z: Zustand; q: Quelle; s: Snap; zurueck: () => void }) {
  const [p, setzeP] = useState("/"); const [w, setzeW] = useState<string[]>([]); const [ziel, setzeZ] = useState(z.system === "windows" ? "C:\\Wiederhergestellt" : "/tmp/wiederhergestellt"); const [ue, setzeU] = useState(false); const [id, setzeId] = useState(""); const [sto, setzeSto] = useState("local-lvm");
  const d = useDaten<Datei[]>(`/api/dateien?quelle=${q}&snapshot=${s.id}&pfad=${encodeURIComponent(p)}`); const vm = z.system === "proxmox" && s.paths.length === 1 && s.paths[0]!.includes("vzdump-"); const teile = p.split("/").filter(Boolean);
  return <div class="schmal"><p><button type="button" class="klein" onClick={zurueck}>← {t("Anderen Stand wählen")}</button></p><h1>{t("Stand vom {0}", zeitpunkt(Date.parse(s.time) / 1000))}</h1><Lauf z={z} />
    {vm ? <Karte titel={t("VM oder Container wiederherstellen")}><p>{t("Es entsteht eine neue VM. Die vorhandene bleibt unverändert, bis du sie selbst löschst.")}</p><Feld name="nid" titel={t("Neue VM-ID")} hilfe={t("Eine freie Nummer ab 100.")} wert={id} setze={setzeId} /><Feld name="sto" titel={t("Ziel-Speicher")} hilfe={t("Name des Speichers in Proxmox, zum Beispiel local-lvm.")} wert={sto} setze={setzeSto} /><div class="knoepfe"><Knopf haupt tu={() => api("POST", "/api/pve/wiederherstellen", { snapshot: s.id, quelle: q, neue_id: id, storage: sto })} fertig={t("Fertig. Bitte in Proxmox starten und prüfen.")}>{t("Wiederherstellen")}</Knopf></div></Karte> : <>
    <Karte titel={t("1. Dateien und Ordner auswählen")}><p class="pfad"><button type="button" onClick={() => setzeP("/")}>{t("Anfang")}</button>{teile.map((x, i) => <>/<button type="button" onClick={() => setzeP("/" + teile.slice(0, i + 1).join("/"))}>{x}</button></>)}</p>{d.fehler && <Meldung stufe="schlecht">{d.fehler}</Meldung>}
      <div class={`dateien ${d.laedt ? "laden" : ""}`}>{(d.d ?? []).map((x) => <div key={x.path}><input type="checkbox" aria-label={x.name} checked={w.includes(x.path)} onChange={(e) => setzeW(e.currentTarget.checked ? [...w, x.path] : w.filter((y) => y !== x.path))} />{x.type === "dir" ? <button type="button" class="name ordner" onClick={() => setzeP(x.path)}>{x.name}</button> : <span class="name">{x.name}</span>}<span class="hinweis">{x.type === "dir" ? "" : groesse(x.size)}</span></div>)}</div><p class="hinweis">{w.length ? t("{0} ausgewählt", w.length) : t("Ohne Auswahl wird alles wiederhergestellt.")}</p></Karte>
    <Karte titel={t("2. Ziel")}><Feld name="ziel" titel={t("Zielordner")} hilfe={t("Ein leerer Ordner ist am sichersten. Darin entsteht die ursprüngliche Ordnerstruktur.")} wert={ziel} setze={setzeZ} /><label class="wahl"><input type="checkbox" checked={ue} onChange={(e) => setzeU(e.currentTarget.checked)} />{t("Vorhandene Dateien am Ziel überschreiben")}</label><div class="knoepfe"><Knopf haupt gesperrt={z.lauf.aktiv} tu={async () => { if (ue && !confirm(t("Vorhandene Dateien in {0} werden ersetzt. Fortfahren?", ziel))) return; await api("POST", "/api/wiederherstellen", { snapshot: s.id, quelle: q, pfade: w, ziel, ueberschreiben: ue }); }} fertig={t("Gestartet. Das Ergebnis steht im Protokoll.")}>{t("Wiederherstellen")}</Knopf></div></Karte></>}</div>;
}
const Protokoll = ({ z }: { z: Zustand }) => <><h1>{t("Protokoll")}</h1><Karte>{z.protokoll.length ? <table><tbody>{[...z.protokoll].reverse().map((x) => <tr><td style="white-space:nowrap">{zeitpunkt(x.zeit)}</td><td><Zeichen stufe={x.ok ? "gut" : "schlecht"} /></td><td>{ts(x.text)}</td></tr>)}</tbody></table> : <p class="leer">{t("Keine Einträge.")}</p>}</Karte></>;

function App() {
  const [ok, setzeOk] = useState(false); const [seite = ""] = useWeg(); const { d: z, fehler, neu } = useDaten<Zustand>(ok ? "/api/zustand" : null, 2000);
  useEffect(() => {
    const m = /^#([0-9a-f]{40})$/.exec(location.hash); if (m) { sessionStorage.setItem("token", m[1]!); history.replaceState(null, "", "/"); }
    setzeKopf({ "X-TB-Token": sessionStorage.getItem("token") ?? "" }); setzeOk(true);
  }, []);
  if (!z) return <main class="schmal">{fehler ? <Meldung stufe="schlecht">{t("Bitte die Oberfläche über das Startmenü oder mit „sudo tandembackup-agent oeffnen“ öffnen.")}</Meldung> : <p class="leer">{t("Wird geladen …")}</p>}</main>;
  const fertig = z.gekoppelt && z.repo_bereit && z.bestaetigt;
  return <><Kopf titel="TandemBackup" aktiv={seite} wege={fertig ? [["", t("Übersicht")], ["plaene", t("Pläne")], ["wieder", t("Wiederherstellen")], ["protokoll", t("Protokoll")]] : []} /><main>{fehler && <Meldung stufe="schlecht">{fehler}</Meldung>}{!fertig ? <Einrichten z={z} neu={neu} /> : seite === "plaene" ? <Plaene z={z} neu={neu} /> : seite === "wieder" ? <Wieder z={z} /> : seite === "protokoll" ? <Protokoll z={z} /> : <Start z={z} neu={neu} />}</main></>;
}
render(<App />, document.getElementById("app")!);
