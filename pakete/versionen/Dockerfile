# Wird nie gebaut. Dependabot meldet hierüber neue Versionen von restic und rest-server.
# Danach die Prüfsummen im Dockerfile anpassen, test/versionen.sh erzwingt den Gleichstand.
FROM restic/restic:0.20.0 AS restic
FROM restic/rest-server:0.15.0 AS rest-server
