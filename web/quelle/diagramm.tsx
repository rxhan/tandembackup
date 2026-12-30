// Liniendiagramm und gestapelte Flächen mit Fadenkreuz, Tastatur und Tabelle.
import { useEffect, useRef, useState } from "preact/hooks";
import { sprache, t } from "./gemein";

export type Punkt = { t: number; v: number[] };
export type Reihe = { name: string; farbe: string };

function schritte(max: number): number[] {
  if (max <= 0) return [0, 1];
  const roh = max / 4, p = 10 ** Math.floor(Math.log10(roh)), s = [1, 2, 2.5, 5, 10].map((x) => x * p).find((x) => x >= roh)!;
  const l = []; for (let i = 0; i * s < max + s; i++) l.push(i * s); return l;
}
function zeiten(von: number, bis: number, anzahl: number): number[] {
  const s = [300, 600, 900, 1800, 3600, 7200, 14400, 21600, 43200, 86400, 172800, 604800, 1209600, 2592000, 7776000].find((x) => (bis - von) / x <= anzahl) ?? 7776000;
  const v = new Date(von * 1000).getTimezoneOffset() * 60, l = [];
  for (let z = Math.ceil((von - v) / s) * s + v; z <= bis; z += s) l.push(z);
  return l;
}

export function Diagramm({ punkte, reihen, format, von, bis, schritt, gestapelt, titel }: {
  punkte: Punkt[]; reihen: Reihe[]; format: (n: number) => string; von: number; bis: number; schritt: number; gestapelt?: boolean; titel: string;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [b, setzeB] = useState(600);
  const [i, setzeI] = useState(-1);
  useEffect(() => { const o = new ResizeObserver((e) => setzeB(Math.max(280, e[0]!.contentRect.width))); o.observe(ref.current!); return () => o.disconnect(); }, []);
  const H = 220, L = 66, R = 10, O = 8, U = 22, lok = sprache === "de" ? "de-DE" : "en-GB";
  const summe = (p: Punkt) => p.v.reduce((a, x) => a + x, 0);
  const max = punkte.reduce((m, p) => Math.max(m, gestapelt ? summe(p) : Math.max(...p.v)), 0);
  const y = schritte(max), oben = y[y.length - 1]!;
  const X = (z: number) => L + ((z - von) / (bis - von)) * (b - L - R), Y = (w: number) => O + (1 - w / oben) * (H - O - U);
  // Ein fehlender Messwert unterbricht die Linie. Lücken bleiben Lücken.
  const teile: Punkt[][] = [];
  punkte.forEach((p, n) => { if (n === 0 || p.t - punkte[n - 1]!.t > schritt * 3) teile.push([]); teile[teile.length - 1]!.push(p); });
  const kante = (p: Punkt, r: number) => gestapelt ? p.v.slice(0, r + 1).reduce((a, x) => a + x, 0) : p.v[r]!;
  const spanne = bis - von;
  const zt = (z: number, lang?: boolean) => new Date(z * 1000).toLocaleString(lok, lang ? { dateStyle: "short", timeStyle: spanne > 7200 ? "short" : "medium" } : spanne <= 172800 ? { hour: "2-digit", minute: "2-digit" } : spanne < 86400 * 200 ? { day: "2-digit", month: "2-digit" } : { month: "short", year: "2-digit" });
  const suche = (x: number) => { const z = von + ((x - L) / (b - L - R)) * spanne; let best = -1, d = Infinity; punkte.forEach((p, n) => { const e = Math.abs(p.t - z); if (e < d) { d = e; best = n; } }); setzeI(best); };
  const p = punkte[i];
  const stich = punkte.filter((_, n) => n % Math.max(1, Math.ceil(punkte.length / 30)) === 0).reverse();
  return <div class="diagramm" ref={ref}>
    <div class={`legende ${gestapelt ? "flaeche" : ""}`}>{reihen.map((r) => <span><i style={`background:${r.farbe}`} />{r.name}</span>)}</div>
    <div style="position:relative">
      <svg viewBox={`0 0 ${b} ${H}`} role="img" aria-label={titel} tabIndex={0}
        onPointerMove={(e) => suche(((e.clientX - e.currentTarget.getBoundingClientRect().left) / e.currentTarget.getBoundingClientRect().width) * b)}
        onPointerLeave={() => setzeI(-1)} onBlur={() => setzeI(-1)}
        onKeyDown={(e) => { if (e.key === "ArrowLeft" || e.key === "ArrowRight") { e.preventDefault(); setzeI((a) => Math.min(punkte.length - 1, Math.max(0, (a < 0 ? punkte.length : a) + (e.key === "ArrowLeft" ? -1 : 1)))); } }}>
        {y.map((w) => <><line x1={L} x2={b - R} y1={Y(w)} y2={Y(w)} stroke={w ? "var(--linie)" : "var(--achse)"} /><text x={L - 6} y={Y(w) + 4} text-anchor="end">{format(w)}</text></>)}
        {zeiten(von, bis, Math.max(2, Math.floor(b / 90))).map((z) => <text x={X(z)} y={H - 6} text-anchor="middle">{zt(z)}</text>)}
        {teile.map((l) => reihen.map((r, n) => {
          const o = l.map((q) => `${X(q.t).toFixed(1)},${Y(kante(q, n)).toFixed(1)}`);
          if (l.length === 1 && !gestapelt) return <circle cx={X(l[0]!.t)} cy={Y(kante(l[0]!, n))} r="2" fill={r.farbe} />;
          if (!gestapelt) return <polyline points={o.join(" ")} fill="none" stroke={r.farbe} stroke-width="2" stroke-linejoin="round" />;
          const u = l.map((q) => `${X(q.t).toFixed(1)},${Y(n ? kante(q, n - 1) : 0).toFixed(1)}`).reverse();
          return <polygon points={[...o, ...u].join(" ")} fill={r.farbe} stroke="var(--flaeche)" stroke-width="1" />;
        }))}
        {p && <line x1={X(p.t)} x2={X(p.t)} y1={O} y2={H - U} stroke="var(--text2)" />}
        {p && !gestapelt && reihen.map((r, n) => <circle cx={X(p.t)} cy={Y(p.v[n]!)} r="4" fill={r.farbe} stroke="var(--flaeche)" stroke-width="2" />)}
      </svg>
      {p && <div class="tipp" style={X(p.t) > b / 2 ? `right:${b - X(p.t) + 10}px` : `left:${X(p.t) + 10}px`}><div>{zt(p.t, true)}</div>{reihen.map((r, n) => <div><i style={`background:${r.farbe}`} /><b>{format(p.v[n]!)}</b>{r.name}</div>)}</div>}
      {!punkte.length && <div class="leer" style="position:absolute;inset:3rem 0 0">{t("Für diesen Zeitraum gibt es noch keine Messwerte.")}</div>}
    </div>
    <details><summary>{t("Als Tabelle")}</summary><div class="rolle" style="max-height:16rem"><table><thead><tr><th>{t("Zeit")}</th>{reihen.map((r) => <th>{r.name}</th>)}</tr></thead>
      <tbody>{stich.map((q) => <tr><td>{zt(q.t, true)}</td>{q.v.map((w) => <td>{format(w)}</td>)}</tr>)}</tbody></table></div></details>
  </div>;
}
