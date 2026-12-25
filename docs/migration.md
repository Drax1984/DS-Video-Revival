# Übernahme aus Video Station

DS Video Revival übernimmt die **Wiedergabepositionen** („Fortsetzen“, „Zuletzt gesehen“) aller Benutzer aus der
Datenbank der früheren Video Station – sofern sie auf der NAS noch vorhanden ist (z.B. vor dem Update auf DSM 7.2.2
oder auf einer anderen NAS, auf der Video Station noch läuft).

Nicht übernommen werden Sammlungen, Favoriten, eigene Metadaten und Plakate.

## Ablauf

1. Weboberfläche → **Einstellungen** → „Übernahme aus Video Station“. Dort steht ein kurzes Script.
2. Script einmal als `root` ausführen: DSM → Systemsteuerung → Aufgabenplaner → Erstellen → Geplante Aufgabe →
   Benutzerdefiniertes Script, Benutzer „root“, Script unter „Aufgabeneinstellungen“ einfügen, speichern,
   markieren und „Ausführen“. Alternativ per SSH nach `sudo -i`.
   Es schreibt `videostation-export.sql` in den Datenordner von DS Video Revival (`/var/packages/dsvideorevival/var`,
   ab 0.7.3; vorher in den ersten Medienordner) und übergibt die Datei dem Paket – nur DS Video Revival darf sie lesen.
   Die Aufgabe danach wieder löschen.
3. „Prüfen“ zeigt, wie viele Positionen gefunden und wie viele Videos zugeordnet wurden. Zugeordnet werden nur Videos,
   die DS Video Revival bereits eingelesen hat – ist die Bibliothek leer oder darf das Paket einen Medienordner nicht
   lesen, steht das dort mit der Abhilfe (Leserechte für „Systeminterner Benutzer“ → `dsvideorevival`, dann unter
   „Medienordner“ einlesen). Liegen die Videos heute unter einem anderen Pfad (z.B. `/volume1/video` →
   `/volume2/video`), die Pfade eintragen und „Erneut prüfen“. „Abbrechen und Exportdatei löschen“ beendet die
   Übernahme ohne Änderung.
4. „… Positionen übernehmen“. Neuere Positionen in DS Video Revival bleiben erhalten, außer „Auch neuere
   Positionen in DS Video Revival überschreiben“ ist angehakt.

Nach dem Übernehmen löscht DS Video Revival die Exportdatei im Datenordner selbst; sie enthält die Dateipfade und
Wiedergabestände aller Benutzer. Liegt sie in einem Medienordner, bitte von Hand löschen.

Meldung „Exportdatei nicht lesbar: … permission denied“ (bis 0.7.2): Das ältere Script legte die Datei im
Medienordner ab; dort entscheiden die Windows-Berechtigungen (ACL) von DSM, ob das Paket sie lesen darf –
`chmod 644` aus dem Script half dagegen nicht. Abhilfe: das aktuelle Script aus Schritt 1 kopieren und erneut
ausführen.

## Technik

- Das Script liest mit `pg_dump` nur die Tabellen `video_file`, `mapper` und `watch_status` der
  PostgreSQL-Datenbank `video_metadata` (nur Daten, im COPY-Format) und hängt die Zuordnung Benutzername → UID aus
  `/etc/passwd` als Kommentarzeilen `-- dsvr-user name:uid` an. Fehlermeldungen landen in `videostation-export.sql.log`.
- DS Video Revival liest nur diese Datei. An DSM, PostgreSQL und Video Station wird nichts geändert.
- Zuordnung: zuerst über den vollständigen Dateipfad (mit optionaler Pfad-Ersetzung), sonst über
  „Ordner/Dateiname“, zuletzt nur über den Dateinamen – beides nur, wenn es in der Bibliothek eindeutig ist.
- Die Spalte mit der Position wird am Namen erkannt; ob sie Sekunden oder Millisekunden enthält, wird an den
  Videolängen abgelesen. Beides ist aus öffentlich bekannten Teilen des Schemas abgeleitet und noch nicht an einer
  echten Video-Station-Datenbank geprüft – „Prüfen“ zeigt die erkannte Spalte und Einheit vor jeder Übernahme an.
