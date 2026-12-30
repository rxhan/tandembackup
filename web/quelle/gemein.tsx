// Gemeinsame Bausteine beider Oberflächen.
import type { ComponentChildren } from "preact";
import { useCallback, useEffect, useRef, useState } from "preact/hooks";
import en from "./en.json";

// --- Sprache: Der deutsche Text ist der Schlüssel, en.json die Übersetzung.
export type Sprache = "de" | "en";
export const sprache: Sprache = ((localStorage.getItem("sprache") ?? (navigator.language.startsWith("de") ? "de" : "en")) as Sprache);
document.documentElement.lang = sprache;
export function setzeSprache(s: Sprache) { localStorage.setItem("sprache", s); location.reload(); }

const woerter = en as Record<string, string>;
const fuelle = (s: string, a: unknown[]) => s.replace(/\{(\d)\}/g, (_, i) => String(a[+i] ?? ""));
export function t(text: string, ...a: unknown[]): string { return fuelle(sprache === "en" ? (woerter[text] ?? text) : text, a); }

// Texte vom Server sind deutsch. Muster mit {0} finden auch Texte mit Werten.
const muster = Object.entries(woerter).filter(([k]) => k.includes("{0}"))
  .map(([k, v]) => ({ re: new RegExp("^" + k.split(/\{\d\}/).map((x) => x.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("([\\s\\S]*?)") + "$"), v, n: k.length }))
  .sort((a, b) => b.n - a.n);
export function ts(text: string): string {
  if (sprache === "de" || !text) return text;
  const s = text.trim();
  if (woerter[s]) return woerter[s];
  for (const m of muster) {
    const f = m.re.exec(s);
    if (f) return fuelle(m.v, f.slice(1).map((x) => (x.length > 3 && x.length < s.length ? ts(x) : x)));
  }
  return text;
}

const lok = sprache === "de" ? "de-DE" : "en-GB";
export const zahl = (n: number, st = 0) => n.toLocaleString(lok, { maximumFractionDigits: st, minimumFractionDigits: st });
export function groesse(n: number): string {
  const e = ["B", "kB", "MB", "GB", "TB"]; let i = 0;
  while (Math.abs(n) >= 1000 && i < e.length - 1) { n /= 1000; i++; }
  return `${zahl(n, i > 1 && n < 100 ? 1 : 0)} ${e[i]}`;
}
export const zeitpunkt = (s: number) => s ? new Date(s * 1000).toLocaleString(lok, { dateStyle: "short", timeStyle: "short" }) : t("noch nie");
export function vor(s: number, jetzt = Date.now() / 1000): string {
  if (!s) return t("noch nie");
  const d = Math.max(0, jetzt - s), f = new Intl.RelativeTimeFormat(lok, { numeric: "always" });
  if (d < 60) return t("gerade eben");
  if (d < 5400) return f.format(-Math.round(d / 60), "minute");
  if (d < 172800) return f.format(-Math.round(d / 3600), "hour");
  return f.format(-Math.round(d / 86400), "day");
}
export function dauer(s: number): string {
  if (s < 90) return t("{0} s", Math.round(s));
  if (s < 5400) return t("{0} min", Math.round(s / 60));
  return t("{0} h", zahl(s / 3600, 1));
}

// --- Verbindung zur API
let kopf: Record<string, string> = {};
export const setzeKopf = (k: Record<string, string>) => { kopf = k; };
export class FelderFehler extends Error { constructor(public felder: Record<string, string>) { super(Object.values(felder).map(ts).join(" ")); } }
export class Abgemeldet extends Error {}
export async function api<T = any>(methode: string, pfad: string, body?: unknown): Promise<T> {
  let r: Response;
  try {
    r = await fetch(pfad, { method: methode, headers: kopf, body: body === undefined ? undefined : JSON.stringify(body) });
  } catch { throw new Error(t("Keine Verbindung. Läuft der Dienst und bist du im Heimnetz?")); }
  if (r.status === 401) throw new Abgemeldet(t("Bitte neu anmelden."));
  const typ = r.headers.get("Content-Type") ?? "";
  if (r.status === 422 && typ.includes("json")) throw new FelderFehler((await r.json()).felder);
  if (!r.ok) throw new Error(ts((await r.text()).trim()) || `HTTP ${r.status}`);
  if (typ.startsWith("image/") || typ.includes("octet-stream")) return (await r.blob()) as T;
  const s = await r.text();
  return (s && typ.includes("json") ? JSON.parse(s) : s) as T;
}

// useDaten lädt und behält den alten Stand, solange neu geladen wird.
export function useDaten<T>(pfad: string | null, takt = 0): { d?: T; fehler?: string; laedt: boolean; neu: () => Promise<void> } {
  const [z, setze] = useState<{ d?: T; fehler?: string; laedt: boolean }>({ laedt: true });
  const aktuell = useRef(pfad); aktuell.current = pfad;
  const neu = useCallback(async () => {
    if (!pfad) return;
    try { const d = await api<T>("GET", pfad); if (aktuell.current === pfad) setze({ d, laedt: false }); }
    catch (e) {
      if (e instanceof Abgemeldet) dispatchEvent(new Event("abgemeldet"));
      if (aktuell.current === pfad) setze((a) => ({ ...a, fehler: (e as Error).message, laedt: false }));
    }
  }, [pfad]);
  useEffect(() => {
    setze((a) => ({ ...a, laedt: true })); void neu();
    if (!takt) return;
    const i = setInterval(() => { if (!document.hidden) void neu(); }, takt);
    return () => clearInterval(i);
  }, [neu, takt]);
  return { ...z, neu };
}

export function useWeg(): string[] {
  const lies = () => location.hash.replace(/^#\/?/, "").split("/").filter(Boolean);
  const [w, setze] = useState(lies);
  useEffect(() => { const f = () => { setze(lies()); scrollTo(0, 0); }; addEventListener("hashchange", f); return () => removeEventListener("hashchange", f); }, []);
  return w;
}

// --- Anzeige
export type Stufe = "gut" | "warn" | "schlecht" | "offen";
const zeichen: Record<Stufe, string> = { gut: "✓", warn: "!", schlecht: "✕", offen: "…" };
const stufenName = () => ({ gut: t("In Ordnung"), warn: t("Achtung"), schlecht: t("Fehler"), offen: t("Offen") });
export const Zeichen = ({ stufe }: { stufe: Stufe }) => <span class={`zeichen ${stufe}`} role="img" aria-label={stufenName()[stufe]}>{zeichen[stufe]}</span>;
export const Meldung = ({ stufe, children }: { stufe: Stufe; children: ComponentChildren }) =>
  <div class={`meldung ${stufe}`} role={stufe === "schlecht" ? "alert" : "status"}><Zeichen stufe={stufe} /><div>{children}</div></div>;
export const Karte = ({ titel, children, klasse = "" }: { titel?: string; children: ComponentChildren; klasse?: string }) =>
  <section class={`karte ${klasse}`}>{titel && <h2>{titel}</h2>}{children}</section>;

// Knopf zeigt Fortschritt und Ergebnis der eigenen Aktion direkt daneben.
export function Knopf({ tu, children, haupt, klein, fertig, gesperrt }: { tu: () => Promise<unknown> | unknown; children: ComponentChildren; haupt?: boolean; klein?: boolean; fertig?: string; gesperrt?: boolean }) {
  const [z, setze] = useState<{ l?: boolean; f?: string; ok?: boolean }>({});
  return <>
    <button type="button" class={`${haupt ? "haupt" : ""} ${klein ? "klein" : ""}`} disabled={z.l || gesperrt} aria-busy={z.l} onClick={async () => {
      setze({ l: true });
      try { await tu(); setze({ ok: true }); if (fertig) setTimeout(() => setze({}), 4000); } catch (e) { setze({ f: (e as Error).message }); }
    }}>{z.l ? t("Bitte warten …") : children}</button>
    {z.f && <Meldung stufe="schlecht">{z.f}</Meldung>}
    {z.ok && fertig && <span role="status">✓ {fertig}</span>}
  </>;
}

export function Feld({ name, titel, hilfe, wert, setze, fehler, typ = "text", vorschlag, fest, ...rest }: {
  name: string; titel: string; hilfe: string; wert: string | number; setze: (w: string) => void; fehler?: string; typ?: string; vorschlag?: string; fest?: boolean;
  platz?: string; min?: number; max?: number; auto?: string;
}) {
  return <div class="feld">
    <label for={name}>{titel}</label>
    <small id={`${name}-h`}>{hilfe}{fest && " " + t("Dieser Wert ist in der Datei .env fest vorgegeben.")}</small>
    <input id={name} type={typ as any} value={wert} disabled={fest} placeholder={rest.platz} min={rest.min} max={rest.max} autocomplete={(rest.auto ?? "off") as any} spellcheck={false}
      aria-invalid={!!fehler} aria-describedby={`${name}-h ${name}-f`} onFocus={(e) => { if (e.currentTarget.value.startsWith("•")) e.currentTarget.select(); }} onInput={(e) => setze(e.currentTarget.value)} />
    {vorschlag && !fest && String(wert) !== vorschlag && <button type="button" class="klein" style="margin-top:.3rem" onClick={() => setze(vorschlag)}>{t("Vorschlag übernehmen: {0}", vorschlag)}</button>}
    <div id={`${name}-f`}>{fehler && <Meldung stufe="schlecht">{ts(fehler)}</Meldung>}</div>
  </div>;
}

export function Sprachwahl() {
  const dunkel = localStorage.getItem("theme") ?? "";
  const [th, setze] = useState(dunkel);
  useEffect(() => { if (th) document.documentElement.dataset.theme = th; else delete document.documentElement.dataset.theme; localStorage.setItem("theme", th); }, [th]);
  return <div style="display:flex;gap:.4rem">
    <select aria-label={t("Darstellung")} style="width:auto;margin:0" value={th} onChange={(e) => setze(e.currentTarget.value)}><option value="">{t("Automatisch")}</option><option value="light">{t("Hell")}</option><option value="dark">{t("Dunkel")}</option></select>
    <select aria-label="Sprache / Language" style="width:auto;margin:0" value={sprache} onChange={(e) => setzeSprache(e.currentTarget.value as Sprache)}><option value="de">Deutsch</option><option value="en">English</option></select>
  </div>;
}
export function Kopf({ titel, wege, aktiv, children }: { titel: string; wege: [string, string][]; aktiv: string; children?: ComponentChildren }) {
  return <header class="kopf"><strong>{titel}</strong><nav aria-label={t("Hauptmenü")}>{wege.map(([w, n]) => <a href={`#/${w}`} aria-current={aktiv === w ? "page" : undefined}>{n}</a>)}</nav><Sprachwahl />{children}</header>;
}
export function herunterladen(name: string, inhalt: Blob | string) {
  const a = document.createElement("a"); a.href = URL.createObjectURL(inhalt instanceof Blob ? inhalt : new Blob([inhalt])); a.download = name; a.click(); setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}
