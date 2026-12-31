// Der deutsche Text ist der Schlüssel, en.json die Übersetzung, wie in der Weboberfläche.
using System;
using System.Collections.Generic;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Text.RegularExpressions;
using System.Web.Script.Serialization;

namespace TandemBackup {
  public static class Texte {
    public static bool Deutsch = CultureInfo.CurrentUICulture.TwoLetterISOLanguageName == "de";
    static readonly Dictionary<string, string> en = Lade();
    static readonly List<KeyValuePair<Regex, string>> muster = en.Where(e => e.Key.Contains("{0}")).OrderByDescending(e => e.Key.Length)
      .Select(e => new KeyValuePair<Regex, string>(new Regex("^" + string.Join("([\\s\\S]*?)", Regex.Split(e.Key, "\\{\\d\\}").Select(Regex.Escape)) + "$"), e.Value)).ToList();

    static Dictionary<string, string> Lade() {
      using (Stream s = Assembly.GetExecutingAssembly().GetManifestResourceStream("en.json"))
      using (var r = new StreamReader(s)) return new JavaScriptSerializer { MaxJsonLength = int.MaxValue }.Deserialize<Dictionary<string, string>>(r.ReadToEnd());
    }
    static string Fuelle(string s, object[] a) {
      return Regex.Replace(s, "\\{(\\d)\\}", m => { int i = m.Groups[1].Value[0] - '0'; return i < a.Length ? Convert.ToString(a[i]) : ""; });
    }
    public static string T(string text, params object[] a) {
      string e; return Fuelle(!Deutsch && en.TryGetValue(text, out e) ? e : text, a);
    }
    // Meldungen des Dienstes sind deutsch, Muster mit {0} finden auch Texte mit Werten.
    public static string Ts(string text) {
      if (Deutsch || string.IsNullOrEmpty(text)) return text;
      string s = text.Trim(), e;
      if (en.TryGetValue(s, out e)) return e;
      foreach (var m in muster) {
        Match f = m.Key.Match(s);
        if (f.Success) return Fuelle(m.Value, f.Groups.Cast<Group>().Skip(1).Select(g => (object)(g.Length > 3 && g.Length < s.Length ? Ts(g.Value) : g.Value)).ToArray());
      }
      return text;
    }
    static readonly DateTime null1970 = new DateTime(1970, 1, 1, 0, 0, 0, DateTimeKind.Utc);
    public static string Zeitpunkt(double s) { return s == 0 ? T("noch nie") : null1970.AddSeconds(s).ToLocalTime().ToString("g"); }
    public static double Jetzt { get { return (DateTime.UtcNow - null1970).TotalSeconds; } }
    public static string Groesse(double b) {
      string[] e = { "B", "kB", "MB", "GB", "TB" }; int i = 0;
      while (b >= 1000 && i < 4) { b /= 1000; i++; }
      return b.ToString(i > 1 && b < 100 ? "N1" : "N0") + " " + e[i];
    }
  }
}
