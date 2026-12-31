// Zwei Aufgaben, streng getrennt: Das Symbol im Infobereich läuft ohne besondere
// Rechte und sieht nur den Kurzstatus. Das Fenster läuft mit Administratorrechten,
// die Windows vorher abfragt.
using System;
using System.ComponentModel;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Security.Principal;
using System.Threading;
using System.Windows.Forms;

[assembly: AssemblyTitle("TandemBackup")]
[assembly: AssemblyProduct("TandemBackup")]

namespace TandemBackup {
  static class Programm {
    [DllImport("user32.dll")] static extern bool SetProcessDPIAware();

    // Nach einem Update startet sich das Programm in der neuen Fassung, mit denselben Rechten wie bisher.
    public static bool NeuStarten;

    [STAThread]
    static void Main(string[] arg) {
      SetProcessDPIAware();
      Application.EnableVisualStyles();
      Application.SetCompatibleTextRenderingDefault(false);
      bool fenster = arg.Length > 0 && arg[0] == "--einstellungen";
      if (fenster && !new WindowsPrincipal(WindowsIdentity.GetCurrent()).IsInRole(WindowsBuiltInRole.Administrator)) { OeffneFenster(); return; }
      bool neu;
      using (var m = new Mutex(true, fenster ? "Local\\TandemBackup-Fenster" : "Local\\TandemBackup-Symbol", out neu)) {
        if (!neu) { if (fenster) MessageBox.Show(Texte.T("Das Fenster ist schon geöffnet."), "TandemBackup"); return; }
        if (fenster) Application.Run(new Fenster()); else Application.Run(new Symbol());
      }
      if (NeuStarten) try { Process.Start(new ProcessStartInfo(Assembly.GetExecutingAssembly().Location, fenster ? "--einstellungen" : "") { UseShellExecute = false }); } catch (Win32Exception) { }
    }

    // „runas“ löst die Abfrage der Benutzerkontensteuerung aus.
    public static void OeffneFenster() {
      try { Process.Start(new ProcessStartInfo(Assembly.GetExecutingAssembly().Location, "--einstellungen") { UseShellExecute = true, Verb = "runas" }); }
      catch (Win32Exception) { } // Abfrage abgelehnt
    }
  }

  public class Symbol : ApplicationContext {
    readonly NotifyIcon icon = new NotifyIcon();
    readonly ToolStripMenuItem lage = new ToolStripMenuItem { Enabled = false }, sichern = new ToolStripMenuItem(), update = new ToolStripMenuItem { Visible = false };
    readonly System.Windows.Forms.Timer uhr = new System.Windows.Forms.Timer { Interval = 1000 };
    readonly Icon gut = Bild(Color.FromArgb(24, 128, 72)), warn = Bild(Color.FromArgb(200, 120, 0)), schlecht = Bild(Color.FromArgb(190, 40, 40));
    bool gemeldet, fragt; string version = "", angeboten = "";

    public Symbol() {
      var menu = new ContextMenuStrip();
      sichern.Text = Texte.T("Jetzt sichern"); sichern.Click += async (s, e) => {
        try { await Agent.Sende("POST", "/api/jetzt/sicherung", null); Melde(ToolTipIcon.Info, Texte.T("Sicherung gestartet.")); } catch (AgentFehler x) { Melde(ToolTipIcon.Warning, Texte.Ts(x.Message)); }
        Frage();
      };
      var oeffnen = new ToolStripMenuItem(Texte.T("TandemBackup öffnen …")); oeffnen.Font = new Font(oeffnen.Font, FontStyle.Bold); oeffnen.Click += (s, e) => Programm.OeffneFenster();
      var ende = new ToolStripMenuItem(Texte.T("Symbol ausblenden")); ende.Click += (s, e) => { icon.Visible = false; ExitThread(); };
      menu.Items.AddRange(new ToolStripItem[] { lage, new ToolStripSeparator(), oeffnen, sichern, update, new ToolStripSeparator(), ende });
      update.Click += (s, e) => Programm.OeffneFenster();
      menu.Opening += (s, e) => Frage();
      icon.ContextMenuStrip = menu; icon.Icon = warn; icon.Text = "TandemBackup"; icon.Visible = true;
      icon.DoubleClick += (s, e) => Programm.OeffneFenster();
      uhr.Tick += (s, e) => { uhr.Interval = 30000; Frage(); }; uhr.Start();
    }

    void Melde(ToolTipIcon art, string text) { icon.ShowBalloonTip(8000, "TandemBackup", text, art); }

    // Deute übersetzt den Kurzstatus in Stufe (0 gut, 1 Hinweis, 2 Fehler) und Text.
    public static int Deute(Werte z, double jetzt, out string text) {
      double letzte = z.Zahl("letzte");
      if (!z.Ja("eingerichtet")) { text = Texte.T("Noch nicht eingerichtet."); return 1; }
      if (z.Ja("aktiv")) { text = Texte.T("Läuft gerade: {0} %", Math.Round(z.Zahl("anteil") * 100)); return 0; }
      if (z.Ja("fehler")) { text = Texte.T("Die letzte Sicherung ist fehlgeschlagen."); return 2; }
      if (!z.Ja("plan")) { text = Texte.T("Noch kein Sicherungsplan angelegt."); return 1; }
      if (letzte > 0 && jetzt - letzte > 3 * 86400) { text = Texte.T("Letzte Sicherung: {0}", Texte.Zeitpunkt(letzte)); return 2; }
      if (!z.Ja("node_da")) { text = Texte.T("Der Node ist gerade nicht erreichbar."); return 1; }
      text = Texte.T("Letzte Sicherung: {0}", Texte.Zeitpunkt(letzte)); return 0;
    }

    async void Frage() {
      if (fragt) return;
      fragt = true;
      string text, neu = ""; int stufe; bool bereit = false;
      try { var z = new Werte(await Agent.Hole("/api/status")); stufe = Deute(z, Texte.Jetzt, out text); neu = z.Text("update");
        if (version != "" && z.Text("version") != version) { Programm.NeuStarten = true; icon.Visible = false; ExitThread(); return; }
        version = z.Text("version"); bereit = z.Ja("eingerichtet") && z.Ja("plan") && !z.Ja("aktiv"); }
      catch (AgentFehler x) { stufe = 2; text = Texte.Ts(x.Message); }
      fragt = false;
      icon.Icon = stufe == 0 ? gut : stufe == 1 ? warn : schlecht;
      string t = "TandemBackup: " + text; icon.Text = t.Length > 63 ? t.Substring(0, 62) + "…" : t; // Grenze von Windows
      lage.Text = text; sichern.Enabled = bereit;
      update.Visible = neu != ""; update.Text = Texte.T("Update auf {0} installieren …", neu);
      if (neu != "" && neu != angeboten) Melde(ToolTipIcon.Info, Texte.T("Version {0} ist verfügbar.", neu));
      angeboten = neu;
      if (stufe == 2 && !gemeldet) Melde(ToolTipIcon.Warning, text);
      gemeldet = stufe == 2;
    }

    // Zwei verbundene Ringe für die beiden Standorte.
    public static Icon Bild(Color c) {
      using (var b = new Bitmap(32, 32)) {
        using (Graphics g = Graphics.FromImage(b)) using (var p = new Pen(c, 5)) {
          g.SmoothingMode = SmoothingMode.AntiAlias;
          g.DrawEllipse(p, 3, 7, 17, 17); g.DrawEllipse(p, 12, 7, 17, 17);
        }
        return Icon.FromHandle(b.GetHicon()); // drei Stück je Programmlauf
      }
    }
  }
}
