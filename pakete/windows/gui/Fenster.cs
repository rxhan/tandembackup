using System;
using System.Collections.Generic;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Threading.Tasks;
using System.Windows.Forms;

namespace TandemBackup {
  // Bausteine, damit alle Seiten gleich aussehen und sich an Schriftgröße und Sprache anpassen.
  public static class Bau {
    public static TableLayoutPanel Stapel(params Control[] c) {
      var p = new TableLayoutPanel { Dock = DockStyle.Fill, ColumnCount = 1, AutoScroll = true, Padding = new Padding(12) };
      p.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 100));
      foreach (Control x in c) { p.RowStyles.Add(new RowStyle(x is ListView || x is TreeView || x is ListBox ? SizeType.Percent : SizeType.AutoSize, 100)); p.Controls.Add(x); }
      return p;
    }
    public static FlowLayoutPanel Reihe(params Control[] c) {
      var p = new FlowLayoutPanel { AutoSize = true, AutoSizeMode = AutoSizeMode.GrowAndShrink, Dock = DockStyle.Fill, Margin = new Padding(0, 2, 0, 6) };
      p.Controls.AddRange(c); return p;
    }
    public static Label Text(string s, bool fett = false) {
      var l = new Label { Text = s, AutoSize = true, Margin = new Padding(3, 6, 3, 2), UseMnemonic = false, MaximumSize = new Size(820, 0) };
      if (fett) l.Font = new Font(SystemFonts.MessageBoxFont, FontStyle.Bold);
      return l;
    }
    public static TextBox Feld(string name, string wert = "", int breite = 380) { return new TextBox { Name = name, Text = wert, Width = breite, AccessibleName = name }; }
    public static ListView Liste(string name, params string[] spalten) {
      var l = new ListView { Name = name, View = View.Details, FullRowSelect = true, HideSelection = false, MultiSelect = false, Dock = DockStyle.Fill, MinimumSize = new Size(0, 90) };
      foreach (string s in spalten) l.Columns.Add(s, 150);
      return l;
    }
    public static void Spalten(ListView l) { if (l.Items.Count > 0) l.AutoResizeColumns(ColumnHeaderAutoResizeStyle.ColumnContent); foreach (ColumnHeader c in l.Columns) c.Width = Math.Max(c.Width + 8, TextRenderer.MeasureText(c.Text, l.Font).Width + 24); }
  }

  public class Fenster : Form {
    public static Func<string, bool> Sicher = s => MessageBox.Show(s, "TandemBackup", MessageBoxButtons.YesNo, MessageBoxIcon.Warning, MessageBoxDefaultButton.Button2) == DialogResult.Yes;
    readonly Label meldung = new Label { Name = "meldung", Dock = DockStyle.Bottom, AutoSize = false, Height = 44, Padding = new Padding(12, 6, 12, 6), UseMnemonic = false };
    readonly Panel inhalt = new Panel { Dock = DockStyle.Fill };
    readonly Timer uhr = new Timer { Interval = 2000 };
    Werte z; string ansicht = "", version = ""; bool laedt; Action aktualisiere = () => { };

    public Fenster() {
      Text = "TandemBackup"; Font = SystemFonts.MessageBoxFont; AutoScaleMode = AutoScaleMode.Font; ClientSize = new Size(900, 620); MinimumSize = new Size(720, 520); StartPosition = FormStartPosition.CenterScreen;
      Icon = Symbol.Bild(Color.FromArgb(24, 128, 72));
      Controls.Add(inhalt); Controls.Add(meldung);
      uhr.Tick += async (s, e) => { if (WindowState != FormWindowState.Minimized) await Lade(); };
      Load += async (s, e) => { await Lade(); uhr.Start(); };
    }

    void Melde(string s, bool gut) { meldung.Text = s; meldung.ForeColor = gut ? Color.FromArgb(20, 110, 60) : Color.FromArgb(180, 30, 30); }

    async Task Lade() {
      if (laedt) return;
      laedt = true;
      try {
        z = new Werte(await Agent.Hole("/api/zustand"));
        if (version != "" && z.Text("version") != version) { uhr.Stop(); Programm.NeuStarten = true; Close(); return; }
        version = z.Text("version");
        string neu = !z.Ja("gekoppelt") ? "koppeln" : !z.Ja("repo_bereit") ? "repository" : !z.Ja("bestaetigt") ? "blatt" : "fertig";
        if (neu != ansicht) { ansicht = neu; Zeige(neu == "koppeln" ? Koppeln() : neu == "repository" ? Repository() : neu == "blatt" ? Blatt() : Seiten()); if (neu != "fertig") Melde("", true); }
        aktualisiere();
      } catch (AgentFehler x) { Melde(Texte.Ts(x.Message), false); }
      finally { laedt = false; }
    }
    void Zeige(Control c) {
      aktualisiere = ansicht == "fertig" ? aktualisiere : () => { };
      foreach (Control a in inhalt.Controls.Cast<Control>().ToList()) a.Dispose();
      inhalt.Controls.Clear(); c.Dock = DockStyle.Fill; inhalt.Controls.Add(c);
    }

    Button Knopf(string name, string text, Func<Task> tu, string fertig = "") {
      var b = new Button { Name = name, Text = text, AutoSize = true, AutoSizeMode = AutoSizeMode.GrowAndShrink, Padding = new Padding(8, 3, 8, 3), UseMnemonic = false };
      b.Click += async (s, e) => {
        b.Enabled = false; Melde(Texte.T("Bitte warten …"), true);
        try { await tu(); Melde(fertig, true); }
        catch (AgentFehler x) { Melde(Texte.Ts(x.Message), false); }
        catch (Exception x) { Melde(x.Message, false); }
        if (!b.IsDisposed) b.Enabled = true;
        await Lade();
      };
      return b;
    }

    // --- Einrichtung
    Control Koppeln() {
      TextBox host = Bau.Feld("host", z.Text("host")), code = Bau.Feld("code"), name = Bau.Feld("name", z.Text("name")), ip = Bau.Feld("ip");
      return Bau.Stapel(Bau.Text(Texte.T("Schritt {0} von 3", 1) + ": " + Texte.T("Koppeln"), true), Bau.Text(Texte.T("Erzeuge auf deinem Node unter „Geräte“ einen Kopplungscode und trage ihn hier ein.")),
        Bau.Text(Texte.T("Adresse des Nodes") + " (backup.example.com:8443)"), host, Bau.Text(Texte.T("Kopplungscode")), code,
        Bau.Text(Texte.T("Name dieses Geräts")), name, Bau.Text(Texte.T("IP-Adresse des Nodes im Heimnetz") + ". " + Texte.T("Nur nötig, wenn dein Router den Namen im Heimnetz nicht auflöst. Danach merkt sich der Agent die Adresse selbst.")), ip,
        Bau.Reihe(Knopf("koppeln", Texte.T("Koppeln"), () => Agent.Sende("POST", "/api/koppeln", new { host = host.Text, code = code.Text, name = name.Text, ip = ip.Text }))));
    }

    Control Repository() {
      var neu = new RadioButton { Name = "neu", AutoSize = true, Checked = true, Text = Texte.T("Neues Repository anlegen") }; var bei = new RadioButton { Name = "bei", AutoSize = true, Text = Texte.T("Vorhandenem Repository beitreten") };
      TextBox pw = Bau.Feld("pw"); pw.UseSystemPasswordChar = true; pw.Enabled = false; bei.CheckedChanged += (s, e) => pw.Enabled = bei.Checked;
      return Bau.Stapel(Bau.Text(Texte.T("Schritt {0} von 3", 2) + ": " + Texte.T("Repository"), true), Bau.Text(Texte.T("Das Passwort deiner Sicherungen entsteht auf diesem Gerät und verlässt es nicht. Auch der Node kennt es nicht.")),
        neu, Bau.Text(Texte.T("Für das erste Gerät im Haushalt oder bei eigenem Repository.")), bei, Bau.Text(Texte.T("Für jedes weitere Gerät und nach einem Gerätewechsel. Das Passwort steht auf dem Notfallblatt.")),
        Bau.Text(Texte.T("Passwort vom Notfallblatt")), pw,
        Bau.Reihe(Knopf("weiter", Texte.T("Weiter"), () => {
          if (bei.Checked && pw.Text.Trim() == "") throw new AgentFehler("Bitte das Passwort eingeben");
          return Agent.Sende("POST", "/api/einrichten", new { passwort = bei.Checked ? pw.Text : "" });
        })));
    }

    async Task<Notfallblatt> HoleBlatt() { return new Notfallblatt(new Werte(await Agent.Hole("/api/notfallblatt?form=json"))); }
    Button[] BlattKnoepfe() {
      return new[] {
        Knopf("drucken", Texte.T("Notfallblatt drucken …"), async () => { using (var d = await HoleBlatt()) using (var p = new PrintDialog { Document = d, UseEXDialog = true }) if (p.ShowDialog(this) == DialogResult.OK) d.Print(); }),
        Knopf("ansehen", Texte.T("Notfallblatt ansehen"), async () => { using (var d = await HoleBlatt()) using (var p = new PrintPreviewDialog { Document = d, Width = 800, Height = 900 }) p.ShowDialog(this); }) };
    }
    Control Blatt() {
      TextBox pc = Bau.Feld("pc", "", 120);
      return Bau.Stapel(Bau.Text(Texte.T("Schritt {0} von 3", 3) + ": " + Texte.T("Notfallblatt"), true), Bau.Text(Texte.T("Ohne dieses Passwort sind die Daten endgültig verloren.") + " " + Texte.T("Niemand kann es zurücksetzen."), true),
        Bau.Text(Texte.T("Drucke das Notfallblatt zweimal aus und bewahre es getrennt von deinen Geräten auf.")), Bau.Reihe(BlattKnoepfe()),
        Bau.Text(Texte.T("Prüfcode")), Bau.Text(Texte.T("Sechs Ziffern unten auf dem gedruckten Blatt. Gib sie ein, wenn es sicher abgelegt ist.")), pc,
        Bau.Reihe(Knopf("abgelegt", Texte.T("Sicher abgelegt"), () => Agent.Sende("POST", "/api/bestaetigen", new { code = pc.Text }), Texte.T("Eingerichtet. Lege jetzt einen Plan an."))));
    }

    // --- Seiten
    Control Seiten() {
      aktualisiere = () => { };
      var t = new TabControl { Name = "seiten" };
      foreach (var s in new[] { new { n = Texte.T("Übersicht"), c = Uebersicht() }, new { n = Texte.T("Pläne"), c = Plaene() }, new { n = Texte.T("Wiederherstellen"), c = Wieder() }, new { n = Texte.T("Protokoll"), c = Protokoll() } }) {
        var p = new TabPage(s.n) { UseVisualStyleBackColor = true }; p.Controls.Add(s.c); t.TabPages.Add(p);
      }
      if (z.Liste("plaene").Count == 0) t.SelectedIndex = 1;
      return t;
    }

    Control Uebersicht() {
      Label lage = Bau.Text("", true), lauf = Bau.Text(""), letzte = Bau.Text(""), wart = Bau.Text(""); lage.Name = "lage";
      var balken = new ProgressBar { Width = 420, Maximum = 1000, Visible = false }; TextBox host = Bau.Feld("adresse", z.Text("host"));
      Button jetzt = Knopf("sichern", Texte.T("Jetzt sichern"), () => Agent.Sende("POST", "/api/jetzt/sicherung", null), Texte.T("Sicherung gestartet."));
      Func<string, string, string, Button> auftrag = (n, text, art) => Knopf(n, text, () => Agent.Sende("POST", "/api/jetzt/" + art, null), Texte.T("Gestartet"));
      Button frei = Knopf("freigeben", Texte.T("Auffälligkeiten freigeben"), async () => { if (Sicher(Texte.T("Auffälligkeiten geprüft und als harmlos eingestuft?"))) await Agent.Sende("POST", "/api/akzeptieren", null); });
      var verwaltung = Bau.Stapel(Bau.Text(Texte.T("Verwaltungsgerät"), true), wart, Bau.Reihe(auftrag("pruefen", Texte.T("Repository prüfen"), "pruefung"), auftrag("testen", Texte.T("Kopie beim Partner testen"), "testrestore"), auftrag("aufraeumen", Texte.T("Aufräumen"), "wartung"), frei));
      verwaltung.AutoSize = true; verwaltung.AutoScroll = false; verwaltung.Padding = new Padding(0);
      Label stand = Bau.Text(""); stand.Name = "updatestand"; bool setzt = false;
      Button update = Knopf("update", Texte.T("Jetzt aktualisieren"), () => Agent.Sende("POST", "/api/update", null), Texte.T("Die Echtheit ist geprüft, die Installation läuft. Dieses Fenster öffnet sich danach neu."));
      var auto = new CheckBox { Name = "updateauto", AutoSize = true, Margin = new Padding(8, 8, 3, 3), Text = Texte.T("Neue Versionen automatisch installieren") };
      auto.CheckedChanged += async (s, e) => {
        if (setzt) return;
        try { await Agent.Sende("PUT", "/api/update", new { automatisch = auto.Checked }); Melde(Texte.T("Gespeichert"), true); } catch (AgentFehler x) { Melde(Texte.Ts(x.Message), false); }
      };
      var knoepfe = new List<Control> { jetzt }; knoepfe.AddRange(BlattKnoepfe());
      aktualisiere += () => {
        bool plan = z.Liste("plaene").Any(p => p.Ja("aktiv")); Werte l = z.Teil("lauf"); Werte m = z.Liste("protokoll").LastOrDefault();
        lage.Text = z.Text("node_fehler") != "" ? Texte.T("Der Node ist gerade nicht erreichbar.") + " " + Texte.T("Bist du im Heimnetz? Verpasste Sicherungen werden nachgeholt, wenn das beim Plan eingeschaltet ist.") : plan ? Texte.T("Bereit. Sicherungen laufen automatisch.") : Texte.T("Noch kein Sicherungsplan angelegt.");
        lauf.Text = l.Ja("aktiv") ? Texte.Ts(l.Text("was")) + " " + l.Text("details") : ""; balken.Visible = l.Ja("aktiv"); balken.Value = Math.Max(0, Math.Min(1000, (int)(l.Zahl("anteil") * 1000)));
        letzte.Text = m == null ? "" : Texte.T("Letzte Meldung") + ": " + Texte.Zeitpunkt(m.Zahl("zeit")) + "  " + Texte.Ts(m.Text("text")); letzte.ForeColor = m == null || m.Ja("ok") ? SystemColors.ControlText : Color.FromArgb(180, 30, 30);
        Werte u = z.Teil("update"); string da = Texte.T("Installiert ist Version {0}.", z.Text("version"));
        stand.Text = da + " " + (u.Text("hindernis") != "" ? Texte.Ts(u.Text("hindernis")) : u.Text("version") != "" ? Texte.T("Version {0} ist verfügbar.", u.Text("version")) : Texte.T("Der Node hält keine neuere Version bereit."));
        update.Visible = u.Text("version") != "" && u.Text("hindernis") == ""; update.Enabled = !l.Ja("aktiv"); auto.Visible = u.Text("hindernis") == "";
        if (!auto.Focused) { setzt = true; auto.Checked = u.Ja("automatisch"); setzt = false; }
        jetzt.Enabled = plan && !l.Ja("aktiv"); verwaltung.Visible = z.Ja("verwaltung");
        wart.Text = Texte.T("Dieses Gerät räumt auf (behalten: {0}), prüft das Repository und testet die Kopie beim Partner.", z.Text("behalten"));
      };
      return Bau.Stapel(lage, lauf, balken, letzte, Bau.Reihe(knoepfe.ToArray()), Bau.Text(Texte.T("Verbindung zum Node"), true), Bau.Text(Texte.T("Nur ändern, wenn der Node eine neue Adresse bekommen hat. Sie wird vor dem Speichern geprüft.")),
        Bau.Reihe(host, Knopf("aendern", Texte.T("Adresse ändern"), () => Agent.Sende("POST", "/api/node", new { host = host.Text }), Texte.T("Gespeichert"))),
        Bau.Text(Texte.T("Updates"), true), stand, Bau.Text(Texte.T("Das Paket kommt von deinem Node. Vor der Installation prüft dieses Gerät am Herkunftsnachweis, dass es wirklich von TandemBackup stammt.")), Bau.Reihe(update, auto), verwaltung);
    }

    static Dictionary<string, object> AlsPlan(Werte p) {
      return new Dictionary<string, object> { { "name", p.Text("name") }, { "art", p.Text("art") }, { "pfade", p.Texte("pfade") }, { "ausschluesse", p.Texte("ausschluesse") }, { "gaeste", p.Texte("gaeste") }, { "zeit", p.Text("zeit") }, { "aktiv", p.Ja("aktiv") }, { "nicht_nachholen", p.Ja("nicht_nachholen") } };
    }
    Control Plaene() {
      ListView l = Bau.Liste("plaene", Texte.T("Name"), Texte.T("Täglich um"), Texte.T("Zuletzt"), Texte.T("Gesicherte Ordner")); string stand = null;
      Action<int> bearbeite = async i => {
        List<Werte> alle = z.Liste("plaene");
        using (var d = new PlanFenster(i < 0 ? null : alle[i], async neu => {
          var plaene = alle.Select(AlsPlan).ToList(); if (i < 0) plaene.Add(neu); else plaene[i] = neu;
          await Agent.Sende("PUT", "/api/plaene", plaene);
        })) if (d.ShowDialog(this) == DialogResult.OK) Melde(Texte.T("Gespeichert"), true);
        await Lade();
      };
      var neuK = new Button { Name = "planneu", Text = Texte.T("Neuer Plan …"), AutoSize = true, Padding = new Padding(8, 3, 8, 3) }; neuK.Click += (s, e) => bearbeite(-1);
      var bearb = new Button { Name = "planbearbeiten", Text = Texte.T("Bearbeiten"), AutoSize = true, Padding = new Padding(8, 3, 8, 3) }; bearb.Click += (s, e) => { if (l.SelectedIndices.Count > 0) bearbeite(l.SelectedIndices[0]); };
      l.DoubleClick += (s, e) => { if (l.SelectedIndices.Count > 0) bearbeite(l.SelectedIndices[0]); };
      Button weg = Knopf("planloeschen", Texte.T("Löschen"), async () => {
        if (l.SelectedIndices.Count == 0) return;
        int i = l.SelectedIndices[0]; List<Werte> alle = z.Liste("plaene");
        if (Sicher(Texte.T("Plan „{0}“ löschen? Vorhandene Sicherungen bleiben erhalten.", alle[i].Text("name")))) await Agent.Sende("PUT", "/api/plaene", alle.Where((p, n) => n != i).Select(AlsPlan).ToList());
      });
      aktualisiere += () => {
        List<string[]> zeilen = z.Liste("plaene").Select(p => new[] { p.Text("name"), p.Ja("aktiv") ? p.Text("zeit") : Texte.T("ausgeschaltet"), Texte.Zeitpunkt(z.Teil("letzte").Zahl(p.Text("name"))), string.Join(", ", p.Texte("pfade")) }).ToList();
        string neu = string.Join("\n", zeilen.Select(x => string.Join("\t", x))); if (neu == stand) return; // sonst ginge die Auswahl verloren
        stand = neu; l.Items.Clear(); foreach (string[] x in zeilen) l.Items.Add(new ListViewItem(x)); Bau.Spalten(l);
      };
      return Bau.Stapel(Bau.Text(Texte.T("Lege fest, welche Ordner gesichert werden.")), l, Bau.Reihe(neuK, bearb, weg));
    }

    Control Wieder() {
      var quelle = new ComboBox { Name = "quelle", DropDownStyle = ComboBoxStyle.DropDownList, Width = 380 }; quelle.Items.AddRange(new object[] { Texte.T("Eigener Node"), Texte.T("Kopie beim Partner") }); quelle.SelectedIndex = 0;
      ListView l = Bau.Liste("staende", Texte.T("Zeit"), Texte.T("Gerät"), Texte.T("Größe"), Texte.T("Gesicherte Ordner"));
      var baum = new TreeView { Name = "baum", CheckBoxes = true, Dock = DockStyle.Fill, MinimumSize = new Size(0, 110), HideSelection = false };
      TextBox ziel = Bau.Feld("ziel", "C:\\Wiederhergestellt"); var ue = new CheckBox { Name = "ueberschreiben", AutoSize = true, Text = Texte.T("Vorhandene Dateien am Ziel überschreiben") };
      List<Werte> staende = new List<Werte>(); string q = "r", stand = "";
      Func<string, Task<TreeNode[]>> hole = async pfad => Werte.AlsListe(await Agent.Hole("/api/dateien?quelle=" + q + "&snapshot=" + stand + "&pfad=" + Uri.EscapeDataString(pfad))).Select(d => {
        bool ordner = d.Text("type") == "dir"; var n = new TreeNode(d.Text("name") + (ordner ? "" : "   " + Texte.Groesse(d.Zahl("size")))) { Tag = d.Text("path"), Name = d.Text("path") };
        if (ordner) n.Nodes.Add(""); // Platzhalter, Inhalt erst beim Aufklappen
        return n;
      }).ToArray();
      Button laden = Knopf("staendeladen", Texte.T("Stände laden"), async () => {
        q = quelle.SelectedIndex == 1 ? "b" : "r"; stand = ""; baum.Nodes.Clear(); l.Items.Clear();
        staende = Werte.AlsListe(await Agent.Hole("/api/snapshots?quelle=" + q)).OrderByDescending(s => DateTime.Parse(s.Text("time"))).ToList();
        foreach (Werte s in staende) l.Items.Add(new ListViewItem(new[] { DateTime.Parse(s.Text("time")).ToLocalTime().ToString("g"), s.Text("hostname"), Texte.Groesse(s.Teil("summary").Zahl("total_bytes_processed")), string.Join(", ", s.Texte("paths")) }));
        Bau.Spalten(l);
      });
      quelle.SelectedIndexChanged += (s, e) => { stand = ""; baum.Nodes.Clear(); l.Items.Clear(); };
      l.SelectedIndexChanged += async (s, e) => {
        if (l.SelectedIndices.Count == 0) return;
        string dieser = stand = staende[l.SelectedIndices[0]].Text("id"); baum.Nodes.Clear(); Melde(Texte.T("Bitte warten …"), true);
        try { TreeNode[] n = await hole("/"); if (stand == dieser) { baum.Nodes.Clear(); baum.Nodes.AddRange(n); Melde("", true); } } catch (AgentFehler x) { Melde(Texte.Ts(x.Message), false); }
      };
      baum.BeforeExpand += async (s, e) => {
        TreeNode n = e.Node; if (n.Nodes.Count != 1 || n.Nodes[0].Tag != null) return;
        string dieser = stand; n.Nodes[0].Text = Texte.T("Wird geladen …"); n.Nodes[0].Tag = "";
        try {
          TreeNode[] k = await hole((string)n.Tag); if (stand != dieser) return;
          n.Nodes.Clear(); foreach (TreeNode x in k) x.Checked = n.Checked; n.Nodes.AddRange(k);
        } catch (AgentFehler x) { n.Nodes[0].Tag = null; n.Nodes[0].Text = ""; n.Collapse(); Melde(Texte.Ts(x.Message), false); }
      };
      baum.AfterCheck += (s, e) => { if (e.Action != TreeViewAction.Unknown) Hake(e.Node); };
      var wahl = new Button { Name = "zielwahl", Text = Texte.T("Durchsuchen …"), AutoSize = true }; wahl.Click += (s, e) => { using (var d = new FolderBrowserDialog()) if (d.ShowDialog(this) == DialogResult.OK) ziel.Text = d.SelectedPath; };
      Button los = Knopf("wiederherstellen", Texte.T("Wiederherstellen"), async () => {
        if (stand == "") throw new AgentFehler("Bitte einen Snapshot wählen");
        if (ue.Checked && !Sicher(Texte.T("Vorhandene Dateien in {0} werden ersetzt. Fortfahren?", ziel.Text))) throw new AgentFehler("Abgebrochen");
        await Agent.Sende("POST", "/api/wiederherstellen?warten=1", new { snapshot = stand, quelle = q, pfade = Gewaehlt(baum.Nodes).ToArray(), ziel = ziel.Text, ueberschreiben = ue.Checked });
      }, Texte.T("Wiederhergestellt. Einzelheiten stehen im Protokoll."));
      return Bau.Stapel(Bau.Reihe(quelle, laden), l, Bau.Text(Texte.T("Ohne Auswahl wird alles wiederhergestellt.")), baum, Bau.Text(Texte.T("Zielordner") + ". " + Texte.T("Ein leerer Ordner ist am sichersten. Darin entsteht die ursprüngliche Ordnerstruktur.")), Bau.Reihe(ziel, wahl), Bau.Reihe(ue, los));
    }
    // Ein Haken gilt für alles darunter. Fehlt unten einer, gilt der Ordner darüber nicht mehr als Ganzes.
    public static void Hake(TreeNode n) {
      foreach (TreeNode k in n.Nodes) { k.Checked = n.Checked; Hake2(k); }
      if (!n.Checked) for (TreeNode p = n.Parent; p != null; p = p.Parent) p.Checked = false;
    }
    static void Hake2(TreeNode n) { foreach (TreeNode k in n.Nodes) { k.Checked = n.Checked; Hake2(k); } }
    public static IEnumerable<string> Gewaehlt(TreeNodeCollection l) {
      foreach (TreeNode n in l) {
        if (n.Checked && !string.IsNullOrEmpty(n.Tag as string)) yield return (string)n.Tag;
        else foreach (string s in Gewaehlt(n.Nodes)) yield return s;
      }
    }

    Control Protokoll() {
      ListView l = Bau.Liste("protokoll", Texte.T("Zeit"), "", Texte.T("Meldung")); string stand = null;
      aktualisiere += () => {
        List<Werte> p = z.Liste("protokoll"); string neu = p.Count + "|" + (p.Count > 0 ? p[p.Count - 1].Zahl("zeit") : 0); if (neu == stand) return;
        stand = neu; l.BeginUpdate(); l.Items.Clear();
        foreach (Werte m in Enumerable.Reverse(p)) l.Items.Add(new ListViewItem(new[] { Texte.Zeitpunkt(m.Zahl("zeit")), m.Ja("ok") ? "OK" : Texte.T("Fehler"), Texte.Ts(m.Text("text")) }) { ForeColor = m.Ja("ok") ? SystemColors.WindowText : Color.FromArgb(180, 30, 30) });
        Bau.Spalten(l); l.EndUpdate();
      };
      return Bau.Stapel(l);
    }

    protected override void Dispose(bool d) { if (d) uhr.Dispose(); base.Dispose(d); }
  }

  public class PlanFenster : Form {
    public PlanFenster(Werte p, Func<Dictionary<string, object>, Task> speichere) {
      Text = p == null ? Texte.T("Neuer Plan") : p.Text("name"); Font = SystemFonts.MessageBoxFont; AutoScaleMode = AutoScaleMode.Font; ClientSize = new Size(560, 600); MinimumSize = new Size(480, 540); StartPosition = FormStartPosition.CenterParent; ShowInTaskbar = false; MinimizeBox = false;
      TextBox name = Bau.Feld("pn", p == null ? Texte.T("Dokumente") : p.Text("name"));
      var zeit = new DateTimePicker { Name = "pz", Format = DateTimePickerFormat.Custom, CustomFormat = "HH:mm", ShowUpDown = true, Width = 90, Value = DateTime.Today.Add(TimeSpan.Parse(p == null ? "20:00" : p.Text("zeit"))) };
      var ordner = new ListBox { Name = "ordner", Dock = DockStyle.Fill, MinimumSize = new Size(0, 90) }; if (p != null) ordner.Items.AddRange(p.Texte("pfade").ToArray());
      var aus = new TextBox { Name = "aus", Multiline = true, Height = 60, Width = 380, ScrollBars = ScrollBars.Vertical, AcceptsReturn = true, Text = p == null ? "" : string.Join("\r\n", p.Texte("ausschluesse")) };
      var aktiv = new CheckBox { Name = "aktiv", AutoSize = true, Text = Texte.T("Eingeschaltet"), Checked = p == null || p.Ja("aktiv") };
      var nachholen = new CheckBox { Name = "nachholen", AutoSize = true, Text = Texte.T("Nachholen, wenn das Gerät dann aus oder unterwegs war"), Checked = p == null || !p.Ja("nicht_nachholen") };
      Label fehler = Bau.Text(""); fehler.Name = "planfehler"; fehler.ForeColor = Color.FromArgb(180, 30, 30);
      var dazu = new Button { Name = "dazu", Text = Texte.T("Ordner hinzufügen …"), AutoSize = true }; dazu.Click += (s, e) => { using (var d = new FolderBrowserDialog()) if (d.ShowDialog(this) == DialogResult.OK && !ordner.Items.Contains(d.SelectedPath)) ordner.Items.Add(d.SelectedPath); };
      var weg = new Button { Name = "entfernen", Text = Texte.T("Entfernen"), AutoSize = true }; weg.Click += (s, e) => { if (ordner.SelectedIndex >= 0) ordner.Items.RemoveAt(ordner.SelectedIndex); };
      var ok = new Button { Name = "speichern", Text = Texte.T("Speichern"), AutoSize = true, Padding = new Padding(8, 3, 8, 3) }; var ab = new Button { Text = Texte.T("Abbrechen"), AutoSize = true, Padding = new Padding(8, 3, 8, 3), DialogResult = DialogResult.Cancel };
      ok.Click += async (s, e) => {
        ok.Enabled = false; fehler.Text = "";
        try {
          await speichere(new Dictionary<string, object> { { "name", name.Text.Trim() }, { "art", "dateien" }, { "pfade", ordner.Items.Cast<string>().ToList() }, { "ausschluesse", aus.Lines.Select(x => x.Trim()).Where(x => x != "").ToList() }, { "gaeste", new string[0] }, { "zeit", zeit.Value.ToString("HH\\:mm") }, { "aktiv", aktiv.Checked }, { "nicht_nachholen", !nachholen.Checked } });
          DialogResult = DialogResult.OK;
        } catch (AgentFehler x) { fehler.Text = Texte.Ts(x.Message); ok.Enabled = true; }
      };
      CancelButton = ab;
      Controls.Add(Bau.Stapel(Bau.Text(Texte.T("Name") + ". " + Texte.T("Diesen Namen sieht auch dein Node. Schreibe nichts Vertrauliches hinein.")), name, Bau.Text(Texte.T("Täglich um")), zeit, nachholen,
        Bau.Text(Texte.T("Gesicherte Ordner")), ordner, Bau.Reihe(dazu, weg), Bau.Text(Texte.T("Ausnahmen") + ". " + Texte.T("Eine je Zeile, zum Beispiel *.tmp oder node_modules.")), aus, aktiv, fehler, Bau.Reihe(ok, ab)));
    }
  }
}
