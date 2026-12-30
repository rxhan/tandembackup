# Mitmachen

1. Architekturregeln in [CLAUDE.md](CLAUDE.md) lesen. Vor allem: Der Node kennt nie Passwörter, Pfade oder Dateinamen.
2. Tests ausführen: `go test ./...` und `bash test/integration/lauf.sh` (braucht Docker mit IPv6 und WireGuard im Kernel).
3. In Code, Tests und Doku nur `example.com`, `example.org` und `2001:db8::/32` verwenden.
4. Beiträge stehen unter der Apache License 2.0.
