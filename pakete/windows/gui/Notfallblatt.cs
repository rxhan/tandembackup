// Druckt das Notfallblatt direkt. So liegt das Passwort nie als Datei auf der Platte.
using System;
using System.Drawing;
using System.Drawing.Printing;
using System.IO;
using System.Windows.Forms;

namespace TandemBackup {
  public class Notfallblatt : PrintDocument {
    readonly Werte w;
    public Notfallblatt(Werte w) { this.w = w; DocumentName = "Notfallblatt"; }

    protected override void OnPrintPage(PrintPageEventArgs e) {
      Zeichne(e.Graphics, e.MarginBounds); e.HasMorePages = false;
    }

    public void Zeichne(Graphics g, RectangleF r) {
      float y = r.Top;
      using (Font titel = new Font("Segoe UI", 20, FontStyle.Bold), ueber = new Font("Segoe UI", 13, FontStyle.Bold), norm = new Font("Segoe UI", 10), fett = new Font("Segoe UI", 10, FontStyle.Bold), pw = new Font("Consolas", 15, FontStyle.Bold), fest = new Font("Consolas", 9)) {
        Action<string, Font, float, float> z = (s, f, breite, abstand) => {
          SizeF m = g.MeasureString(s, f, (int)breite); g.DrawString(s, f, Brushes.Black, new RectangleF(r.Left, y, breite, m.Height + 2)); y += m.Height + abstand;
        };
        z("Notfallblatt TandemBackup", titel, r.Width, 8);
        z("Ohne dieses Passwort sind die Daten endgültig verloren. Niemand kann es zurücksetzen.", fett, r.Width, 4);
        z("Drucke dieses Blatt zweimal und bewahre es getrennt von den Geräten auf, zum Beispiel im Bankschließfach und bei einer Vertrauensperson. Gib es nicht deinem Tandempartner, wenn er deine Daten nicht lesen soll.", norm, r.Width, 14);
        float oben = y, breit = r.Width - 160;
        z("Repository-Passwort", ueber, breit, 4);
        string p = w.Text("passwort"); int mitte = p.IndexOf('-', p.Length / 2);
        z(mitte > 0 ? p.Substring(0, mitte + 1) + "\n" + p.Substring(mitte + 1) : p, pw, breit, 2);
        z("Die Bindestriche gehören zum Passwort, der Zeilenumbruch nicht.", norm, breit, 8);
        z("Repository: " + w.Text("repo") + "\nEigener Node: " + w.Text("host") + "\nErstellt: " + w.Text("datum") + " auf " + w.Text("name"), norm, breit, 8);
        if (w.Text("qr") != "") using (var b = Image.FromStream(new MemoryStream(Convert.FromBase64String(w.Text("qr"))))) g.DrawImage(b, new RectangleF(r.Right - 150, oben, 150, 150));
        y = Math.Max(y, oben + 162);
        string repo = w.Text("repo");
        z("Wiederherstellen ohne diese Software", ueber, r.Width, 4);
        z("1. Das Programm restic von restic.net auf einem beliebigen Computer installieren.\n2. Den Datenträger eines der beiden Nodes anschließen. Unter Windows hilft WSL, da der Datenträger mit einem Linux-Dateisystem formatiert ist.\n3. Der Ordner heißt auf dem eigenen Datenträger eigene/" + repo + ", auf dem des Partners gast/" + repo + ".\n4. Diese Befehle ausführen und das Passwort eingeben:", norm, r.Width, 4);
        z("restic -r /mnt/platte/gast/" + repo + " --no-lock snapshots\nrestic -r /mnt/platte/gast/" + repo + " --no-lock restore latest --target /tmp/wiederhergestellt", fest, r.Width, 4);
        z("5. Sichern mehrere Geräte gemeinsam, statt latest die Kennung aus der Liste angeben.\n6. Ist der aktuelle Stand unbrauchbar, liegen ältere Stände im Ordner rueckfall.", norm, r.Width, 14);
        z("Prüfcode", ueber, r.Width, 4);
        z("Gib diesen Code in TandemBackup ein, wenn das ausgedruckte Blatt sicher abgelegt ist:", norm, r.Width, 4);
        z(w.Text("code"), pw, r.Width, 0);
      }
    }
  }
}
