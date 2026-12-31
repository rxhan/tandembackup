// Verbindung zum Dienst. Sie läuft über tandembackup-agent.exe: Das Programm
// prüft, dass am anderen Ende der Pipe wirklich der Dienst sitzt.
using System;
using System.Collections.Generic;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Text;
using System.Threading.Tasks;
using System.Web.Script.Serialization;

namespace TandemBackup {
  public class AgentFehler : Exception { public AgentFehler(string s) : base(s) { } }

  // Lesender Zugriff auf JSON, fehlende Werte sind leer.
  public class Werte {
    readonly IDictionary<string, object> d;
    public Werte(object o) { d = o as IDictionary<string, object> ?? new Dictionary<string, object>(); }
    object Hol(string k) { object v; return d.TryGetValue(k, out v) ? v : null; }
    public string Text(string k) { return Hol(k) as string ?? ""; }
    public bool Ja(string k) { return Hol(k) is bool && (bool)Hol(k); }
    public double Zahl(string k) { object v = Hol(k); return v == null || v is string ? 0 : Convert.ToDouble(v); }
    public Werte Teil(string k) { return new Werte(Hol(k)); }
    public List<Werte> Liste(string k) { return AlsListe(Hol(k)); }
    public List<string> Texte(string k) {
      var l = new List<string>(); var a = Hol(k) as object[];
      if (a != null) foreach (object x in a) l.Add(Convert.ToString(x));
      return l;
    }
    public static List<Werte> AlsListe(object o) {
      var l = new List<Werte>(); var a = o as object[];
      if (a != null) foreach (object x in a) l.Add(new Werte(x));
      return l;
    }
  }

  public static class Agent {
    public static string Programm = Path.Combine(AppDomain.CurrentDomain.BaseDirectory, "tandembackup-agent.exe");
    static JavaScriptSerializer Json() { return new JavaScriptSerializer { MaxJsonLength = int.MaxValue }; }

    static string Lauf(string argumente, string eingabe) {
      var i = new ProcessStartInfo(Programm, argumente) {
        UseShellExecute = false, CreateNoWindow = true, RedirectStandardInput = true, RedirectStandardOutput = true, RedirectStandardError = true,
        StandardOutputEncoding = Encoding.UTF8, StandardErrorEncoding = Encoding.UTF8 };
      try {
        using (Process p = Process.Start(i)) {
          Task<string> fehler = p.StandardError.ReadToEndAsync();
          byte[] b = new UTF8Encoding(false).GetBytes(eingabe ?? "");
          try { p.StandardInput.BaseStream.Write(b, 0, b.Length); p.StandardInput.Close(); } catch (IOException) { }
          string aus = p.StandardOutput.ReadToEnd();
          p.WaitForExit();
          if (p.ExitCode == 0) return aus;
          string f = fehler.Result.Trim();
          throw new AgentFehler(f.StartsWith("FEHLER: ") ? f.Substring(8) : f);
        }
      } catch (Win32Exception) { throw new AgentFehler("tandembackup-agent.exe fehlt. Bitte TandemBackup neu installieren."); }
    }

    public static Task<object> Hole(string pfad) {
      return Task.Run(() => Json().DeserializeObject(Lauf("api GET \"" + pfad + "\"", null)));
    }
    // Eingaben gehen über die Standardeingabe, damit kein Passwort in der Prozessliste steht.
    public static Task Sende(string methode, string pfad, object rein) {
      return Task.Run(() => { Lauf("api " + methode + " \"" + pfad + "\" -", rein == null ? "null" : Json().Serialize(rein)); });
    }
  }
}
