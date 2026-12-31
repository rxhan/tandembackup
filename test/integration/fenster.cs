// Bedient das Windows-Programm wie ein Mensch, mit echtem Agent und echtem Node.
// Mono ersetzt hier Windows: Rechteabfrage, Pipes und Infobereich prüft das nicht.
using System;
using System.Collections.Generic;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Threading;
using System.Windows.Forms;
using TandemBackup;

static class Pruefung {
  static Form f; static string bilder = "/bilder/";
  static T C<T>(string n, Form w = null) where T : Control {
    for (int i = 0; i < 100; i++) { Control c = (w ?? f).Controls.Find(n, true).FirstOrDefault(); if (c != null) return (T)c; Warte(100); }
    throw new Exception("fehlt: " + n);
  }
  static void Warte(int ms) { DateTime bis = DateTime.Now.AddMilliseconds(ms); while (DateTime.Now < bis) { Application.DoEvents(); Thread.Sleep(10); } }
  static bool Bis(Func<bool> b, int s = 15) { for (int i = 0; i < s * 10; i++) { if (b()) return true; Warte(100); } return b(); }
  static void Pruef(string name, bool gut) { Console.WriteLine((gut ? "OK   " : "FAIL ") + name + (gut ? "" : "\n     | " + C<Label>("meldung").Text)); if (!gut) Bild("fehler-" + name.Replace(' ', '-')); }
  static bool Sagt(string s, int sek = 15) { return Bis(() => C<Label>("meldung").Text.Contains(s), sek); }
  static void Klick(string n, Form w = null) { var b = C<Button>(n, w); Bis(() => b.Enabled); b.PerformClick(); }
  static void Bild(string n) {
    Warte(400); Form w = Application.OpenForms.Cast<Form>().Last();
    using (var b = new Bitmap(w.Width, w.Height)) { using (Graphics g = Graphics.FromImage(b)) g.CopyFromScreen(w.Location, Point.Empty, w.Size); b.Save(bilder + "windows-" + n + ".png"); }
  }
  // Der Dialog hält den Aufrufer an. Die Schritte laufen deshalb in seiner Nachrichtenschleife.
  static void Dialog(string knopf, Action<Form> schritte) {
    Exception fehler = null; var u = new System.Windows.Forms.Timer { Interval = 200 };
    u.Tick += (s, e) => {
      Form p = Application.OpenForms.OfType<PlanFenster>().FirstOrDefault(); if (p == null) return;
      u.Stop(); try { schritte(p); } catch (Exception x) { fehler = x; }
      if (p.Visible && p.DialogResult == DialogResult.None) p.Close();
    };
    u.Start(); C<Button>(knopf).PerformClick(); u.Dispose(); if (fehler != null) throw fehler;
  }

  [STAThread]
  static void Main(string[] a) {
    Console.OutputEncoding = new System.Text.UTF8Encoding(false); TandemBackup.Agent.Programm = "/usr/local/bin/tandembackup-agent"; Texte.Deutsch = true;
    try { Ablauf(a[0], a[1], a[2]); } catch (Exception x) { Console.WriteLine("FAIL Ablauf abgebrochen: " + x); try { Bild("fehler-abbruch"); } catch { } }
    Console.WriteLine("FERTIG"); Environment.Exit(0);
  }

  static void Ablauf(string node, string code, string ip) {
    string text;
    var k = new Dictionary<string, object> { { "eingerichtet", true }, { "plan", true }, { "node_da", true }, { "letzte", 1000000 } };
    Pruef("Symbol: gute Lage grün", Symbol.Deute(new Werte(k), 1000100, out text) == 0); Pruef("Symbol: vier Tage ohne Sicherung rot", Symbol.Deute(new Werte(k), 1000000 + 4 * 86400, out text) == 2);
    k["fehler"] = true; Pruef("Symbol: gescheiterte Sicherung rot", Symbol.Deute(new Werte(k), 1000100, out text) == 2);
    Texte.Deutsch = false; Pruef("Englisch: Meldung des Dienstes mit Werten", Texte.Ts("Plan „X“: Bitte eine Uhrzeit wie 20:30 eingeben").Contains("X") && !Texte.Ts("Plan „X“: Bitte eine Uhrzeit wie 20:30 eingeben").Contains("Uhrzeit")); Texte.Deutsch = true;

    f = new Fenster(); f.Show();
    C<TextBox>("host").Text = node; C<TextBox>("code").Text = "AAAAA-AAAAA"; C<TextBox>("name").Text = "Windows-PC"; C<TextBox>("ip").Text = ip; Bild("koppeln"); Klick("koppeln");
    Pruef("falscher Kopplungscode abgelehnt", Sagt("Der Kopplungscode ist falsch")); Pruef("Eingaben bleiben stehen", C<TextBox>("host").Text == node);
    C<TextBox>("code").Text = code; Klick("koppeln"); C<RadioButton>("neu"); Pruef("gekoppelt", true); Bild("repository");
    C<RadioButton>("bei").Checked = true; C<TextBox>("pw").Text = "FALSCH"; Klick("weiter"); Pruef("falsches Passwort abgelehnt", Bis(() => C<Label>("meldung").Text.Length > 20 && !C<Label>("meldung").Text.StartsWith("Bitte warten")));
    C<RadioButton>("neu").Checked = true; Klick("weiter"); C<TextBox>("pc"); Pruef("Repository angelegt", true); Bild("notfallblatt-schritt");

    var w = new Werte(TandemBackup.Agent.Hole("/api/notfallblatt?form=json").Result);
    using (var b = new Bitmap(1240, 1754)) using (Graphics g = Graphics.FromImage(b)) {
      b.SetResolution(150, 150); using (Graphics h = Graphics.FromImage(b)) { h.Clear(Color.White); h.PageUnit = GraphicsUnit.Display; h.ScaleTransform(1.5f, 1.5f); using (var n = new Notfallblatt(w)) n.Zeichne(h, new RectangleF(80, 60, 667, 1049)); } b.Save(bilder + "windows-notfallblatt.png");
    }
    C<TextBox>("pc").Text = "1"; Klick("abgelegt"); Pruef("falscher Prüfcode abgelehnt", Sagt("Der Prüfcode stimmt nicht"));
    C<TextBox>("pc").Text = w.Text("code"); Klick("abgelegt"); C<TabControl>("seiten"); Pruef("Einrichtung abgeschlossen", true);

    Dialog("planneu", p => { Klick("speichern", p); Pruef("Plan ohne Ordner abgelehnt", Bis(() => C<Label>("planfehler", p).Text.Contains("mindestens einen Ordner")));
    C<ListBox>("ordner", p).Items.Add("/quelle"); C<TextBox>("aus", p).Text = "*.tmp\r\n\r\n"; Bild("plan"); Klick("speichern", p); Bis(() => p.DialogResult == DialogResult.OK); });
    Pruef("Plan gespeichert", Bis(() => C<ListView>("plaene").Items.Count == 1)); Bild("plaene");
    C<TabControl>("seiten").SelectedIndex = 0;
    Pruef("neuer Plan sichert von selbst", Bis(() => new Werte(TandemBackup.Agent.Hole("/api/status").Result).Zahl("letzte") > 0, 60)); Pruef("Übersicht bereit", Bis(() => C<Label>("lage").Text.StartsWith("Bereit"))); Bild("uebersicht");
    Pruef("ohne neue Version kein Update angeboten", C<Label>("updatestand").Text.StartsWith("Installiert ist Version") && !C<Button>("update").Visible);
    C<TextBox>("adresse").Text = "falsch.example.com:99"; Klick("aendern"); Pruef("falsche Node-Adresse abgelehnt", Sagt("Node nicht erreichbar", 40));

    C<TabControl>("seiten").SelectedIndex = 1; Warte(300); C<ListView>("plaene").Items[0].Selected = true; Dialog("planbearbeiten", p => { Pruef("Plan bearbeiten zeigt alle Werte", C<TextBox>("pn", p).Text == "Dokumente" && C<DateTimePicker>("pz", p).Value.ToString("HH:mm") == "20:00" && C<ListBox>("ordner", p).Items.Contains("/quelle") && C<TextBox>("aus", p).Text == "*.tmp"); Pruef("Nachholen ist üblich", C<CheckBox>("nachholen", p).Checked); C<CheckBox>("nachholen", p).Checked = false;
    C<TextBox>("pn", p).Text = "Umbenannt"; C<CheckBox>("aktiv", p).Checked = false; Klick("speichern", p); Bis(() => p.DialogResult == DialogResult.OK); }); Pruef("Plan geändert und ausgeschaltet", Bis(() => C<ListView>("plaene").Items.Count == 1 && C<ListView>("plaene").Items[0].Text == "Umbenannt" && C<ListView>("plaene").Items[0].SubItems[1].Text == "ausgeschaltet"));
    Pruef("Nachholen ausgeschaltet", new Werte(TandemBackup.Agent.Hole("/api/zustand").Result).Liste("plaene")[0].Ja("nicht_nachholen"));

    C<TabControl>("seiten").SelectedIndex = 2; ListView l = C<ListView>("staende"); TreeView t = C<TreeView>("baum");
    C<ComboBox>("quelle").SelectedIndex = 1; Bis(() => { Klick("staendeladen"); Warte(1500); return l.Items.Count > 0; }, 6); Pruef("Stände beim Partner", l.Items.Count > 0);
    l.Items[0].Selected = true; Bis(() => t.Nodes.ContainsKey("/quelle")); TreeNode q = t.Nodes["/quelle"]; q.Expand(); Bis(() => q.Nodes.ContainsKey("/quelle/Fotos")); TreeNode o = q.Nodes["/quelle/Fotos"];
    Pruef("Ausnahme gilt, Dateibaum geladen", o != null && !q.Nodes.ContainsKey("/quelle/weg.tmp"));
    q.Checked = true; Fenster.Hake(q); Pruef("Haken gilt für alles darunter", o.Checked && string.Join(",", Fenster.Gewaehlt(t.Nodes)) == "/quelle");
    foreach (TreeNode x in q.Nodes) if (x != o) { x.Checked = false; Fenster.Hake(x); } Pruef("ein Haken weniger: nur der Rest", string.Join(",", Fenster.Gewaehlt(t.Nodes)) == "/quelle/Fotos");
    C<TextBox>("ziel").Text = "/zurueck"; Bild("wiederherstellen"); Klick("wiederherstellen"); Pruef("aus der Kopie beim Partner wiederhergestellt", Sagt("Wiederhergestellt", 40));
    C<TextBox>("ziel").Text = "relativ"; Klick("wiederherstellen"); Pruef("unvollständiger Zielordner abgelehnt", Sagt("vollständigen Zielordner"));
    C<TabControl>("seiten").SelectedIndex = 3; Bis(() => C<ListView>("protokoll").Items.Count > 1); Bild("protokoll"); Pruef("Protokoll zeigt die Wiederherstellung", C<ListView>("protokoll").Items.Cast<ListViewItem>().Any(x => x.SubItems[2].Text.Contains("/zurueck")));
    C<TabControl>("seiten").SelectedIndex = 1; Warte(300); Fenster.Sicher = s => false; C<ListView>("plaene").Items[0].Selected = true; Klick("planloeschen"); Warte(2500); Pruef("Löschen erst nach Bestätigung", C<ListView>("plaene").Items.Count == 1);
    Fenster.Sicher = s => true; C<ListView>("plaene").Items[0].Selected = true; Klick("planloeschen"); Pruef("Plan gelöscht", Bis(() => C<ListView>("plaene").Items.Count == 0));
    f.Close(); Texte.Deutsch = false; f = new Fenster(); f.Show(); C<TabControl>("seiten"); Warte(1500); C<TabControl>("seiten").SelectedIndex = 0; Bild("uebersicht-en");
  }
}
