# Installation (DSM 7.x)

> Testversion. Erst auf einer Test-NAS oder in Virtual DSM ausprobieren.

## 1. Paket installieren

1. Paket-Zentrum → **Manuelle Installation** → `dsvideorevival-<version>.spk`
2. Hinweis „Paket eines Drittanbieters“ bestätigen (das Paket ist nicht von
   Synology signiert).
3. Assistent: Port (Standard **5180**), DSM-Adresse (Standard
   `http://127.0.0.1:5000`, nur ändern, wenn der DSM-HTTP-Port geändert wurde),
   Medienordner (`movie:/volume1/video/Filme;tvshow:/volume1/video/Serien`).

## 2. Leserechte vergeben (einmalig, Pflicht)

DSM 7 führt Drittanbieterpakete unter einem eigenen Systembenutzer aus.
Systemsteuerung → Freigegebener Ordner → *video* → Bearbeiten → Berechtigungen →
Dropdown **„Systeminterner Benutzer“** → `dsvideorevival` → **Nur Lesen**.

Danach in der Verwaltung (Hauptmenü → *DS Video Revival*) „Bibliothek jetzt
einlesen“. Nicht lesbare Ordner werden dort rot angezeigt.

## 3. App verbinden

DS-Video-App → Adresse: `NAS-IP:5180` (bzw. gewählter Port), DSM-Konto und Passwort.
Nach Umstellung auf die Standardports (3c) genügt `NAS-IP` bzw. die DynDNS-Adresse.

## 3a. Poster, Inhalte, IMDb

Funktioniert ohne Schlüssel: Inhalte und Plakate kommen aus Wikidata/Wikipedia,
Serien aus TVmaze, IMDb-Bewertungen aus den offiziellen IMDb-Datensätzen. Die NAS
braucht dafür Internetzugang. Falsche Treffer: Titel öffnen → „Metadaten
korrigieren“ → IMDb-ID (`tt…`) eintragen. Optional ein TMDb-Schlüssel
(Einstellungen) für mehr Plakate und Hintergrundbilder. Ab 0.5.35 wird eine
eingetragene IMDb-ID mit TMDb-Schlüssel über TMDb aufgelöst (Plakat, Hintergrund,
deutsche Texte; Wikidata nur als Rückfall); ohne Schlüssel kommt das Plakat aus
der englischen Wikipedia, ersatzweise aus Wikimedia Commons (Filmplakat).
Die Zuordnung funktioniert auch für Serien. Ab 0.5.36 werden Plakate auf Gültigkeit
geprüft: Ein fehlendes, leeres oder kaputtes lokales Plakat (`poster.jpg`,
`folder.jpg`, `<Film>.jpg` … – z.B. nach Verschieben des Ordners) fällt auf das
Plakat aus den Metadaten zurück; liefert TMDb in der Detailabfrage kein Plakat,
wird eines aus der Bilderliste des Titels genommen.

## 3b. FFmpeg für MKV/AVI/AC3/DTS

DS Video Revival braucht das Paket **FFmpeg 7** (`ffmpeg7`) der SynoCommunity für Umwandlung, Live-TV, die
Sendungen der TV-Mediatheken, Senderlogos und Vorschaubilder. Ab 0.7.3 lässt es sich auch ohne FFmpeg installieren
(vorher brach das Paket-Zentrum ohne eingetragene SynoCommunity-Paketquelle kommentarlos ab); der Einrichtungs-
assistent erklärt die Abhängigkeit.

- **Automatisch (ab 0.7.3):** Fehlt FFmpeg, zeigt die Weboberfläche „FFmpeg fehlt“ mit dem Knopf
  „FFmpeg 7 installieren …“ (Mediathek, Status, TV-Mediatheken). Nach Zustimmung fragt DS Video Revival den Katalog
  der SynoCommunity für Plattform und DSM-Version der NAS ab; DSM lädt das Paket selbst und installiert es über
  das Paket-Zentrum, mit der DSM-Anmeldung des Administrators (Anmeldemodus „DSM“). Eine Paketquelle wird nicht
  angelegt – für Updates von FFmpeg 7 die Paketquelle wie unten eintragen.
- **Von Hand:** Paket-Zentrum → Einstellungen → Paketquellen → Hinzufügen: Name „SynoCommunity“, Ort
  `https://packages.synocommunity.com/` → unter „Community“ das Paket **FFmpeg 7** installieren.

DS Video Revival findet FFmpeg danach von selbst, ohne Neustart (spätestens nach einer Minute).

**Umwandlung ein-/ausschalten (ab 0.7.3):** Einstellungen → „Wiedergabe und Umwandlung“.
- „Umwandlung erlauben für“ Weboberfläche, DS-video-Apps und Jellyfin-Apps getrennt. Aus: Der Player bekommt
  immer die Originaldatei – FFmpeg wandelt weder um noch verpackt es neu (spart Rechenzeit, Bild und Ton bleiben
  unverändert, z.B. 5.1-Ton). Spielt der Player das Format nicht, hilft ein anderer Player wie VLC.
- „Umwandeln erst ab Dateigröße“ (Schieberegler, 256 MB bis 50 GB): Kleinere Dateien gehen immer im Original
  an den Player. In der Weboberfläche lässt sich eine kleinere Datei über „Umwandeln“ trotzdem umwandeln.
- DS video: Fordert die App „hls“ an (z.B. HEVC, über 1080p, Qualitätsstufe unterwegs), antwortet das Paket bei
  ausgeschalteter Umwandlung mit „raw“ und liefert die Originaldatei. Jellyfin-Apps bekommen dann nur
  Direktwiedergabe angeboten.
- Sendungen der TV-Mediatheken und Senderlisten sind nicht betroffen.

**Anderer Player in der Weboberfläche (ab 0.7.3):** ▶ fragt „Abspielen mit“: hier im Browser, Android: „Andere
App wählen …“ oder VLC, iPhone/iPad: VLC oder Infuse, Mac: IINA, Windows/Linux/Mac: Playlist-Datei (.m3u) für
den Standard-Player, überall: Adresse kopieren (z.B. für VLC → „Netzwerkstream öffnen“). Andere Player bekommen
die Originaldatei über eine Adresse ohne Anmeldung, die 12 Stunden gilt; die Wiedergabeposition speichern sie
nicht. „Auswahl merken“ bzw. „Player“ über der Mediathek legt den Player für diesen Browser fest, „Anderer
Player …“ im Wiedergabefenster wechselt.

## 3c. Verbindung ohne Port (wie früher Video Station)

Ab 0.4.0 richtet das Paket bei der Installation eine Weiterleitung in **DSMs
eigenem Webserver** ein (DSM-Ressourcen-Worker `web-config`, Typ `dsm`, ab DSM
7.2). DSM bleibt auf 5000/5001 mit seinem Zertifikat; nur die DS-video-Apps
werden an das Paket gereicht:

- `query.cgi` mit User-Agent `Synology-DS_video…` → Paket (es meldet die
  Video-Station-APIs unter `/webapi/_dsvr/…`),
- alles unter `/webapi/_dsvr/` → Paket (Port 5180, intern),
- ab 0.6.6 alles unter `/jellyfin/` → Paket (Jellyfin-Schnittstelle, nur wenn
  eingeschaltet; siehe [jellyfin.md](jellyfin.md)).

Anmeldung, Zertifikat, Router, Reverse-Proxy (z.B. Nginx Proxy Manager →
DSM) bleiben wie bisher. In DS video genügt die gleiche Adresse wie in DS file.
Prüfen: Verwaltung → Einstellungen → „Verbindung für DS video“.

Der Port-Modus aus 0.3.x (DSM auf 5010/5011) entfällt; ist er noch aktiv, zeigt
die Verwaltung einen Knopf zum Zurückstellen.

## 4. Fernzugriff (sicher)

DS video nutzt ohne Portangabe dieselben Ports wie DSM (5000 HTTP / 5001
HTTPS; belegt im App-Code `composeValidURL(adresse, https, 5000, 5001)`). Alles,
was für DS file von außen funktioniert, funktioniert damit auch für DS video.

- **QuickConnect** funktioniert: in der App die QuickConnect-ID eintragen. DSM
  reicht die Aufrufe wie bei DS file an das Paket weiter.
- **Eigene Domain mit HTTPS**: Portweiterleitung bzw. Reverse-Proxy (z.B. Nginx
  Proxy Manager) auf DSM (5001 bzw. 5000) – in der App die Domain ohne Port,
  HTTPS an.
- **VPN** (WireGuard/OpenVPN auf Router oder NAS): wie im LAN die NAS-IP ohne Port.

Den internen Port 5180 nicht per Portweiterleitung ins Internet öffnen – er
wird von außen nicht gebraucht.

**Weboberfläche von unterwegs:** Sie ist auch unter der
DSM-Adresse mit `/dsvr/` erreichbar, z.B. `https://nas.example.com:5001/dsvr/`,
und damit überall dort, wo DSM erreichbar ist – auch über **QuickConnect**: im
Browser bei DSM anmelden und im Hauptmenü *DS Video Revival* öffnen. Der
Eintrag öffnet die Weboberfläche immer unter derselben Adresse wie DSM.
Anmeldung wie bisher mit dem DSM-Konto (inkl. 2FA). Unter Systemsteuerung →
Anmeldeportal → Anwendungen kann DSM nur eigene Synology-Anwendungen führen;
für eine eigene Subdomain oder einen eigenen Port gibt es dort unter
„Erweitert“ → „Reverse Proxy“ eine Regel mit Ziel `http://localhost:5180`.

**Vorgeschalteter Reverse-Proxy (z.B. Nginx Proxy Manager):** Damit lange
Filme nicht nach einigen Minuten abbrechen („unexpected end of stream“, auf dem
Fernseher „Video kann nicht abgespielt werden“), beim Proxy-Host unter
„Advanced → Custom Nginx Configuration“ eintragen:

```
proxy_buffering off;
proxy_request_buffering off;
proxy_read_timeout 3600s;
proxy_send_timeout 3600s;
send_timeout 3600s;
```

Grund: nginx bricht eine Antwort ab, wenn der Empfänger 60 s lang nichts liest
(`send_timeout`). Player mit großem Puffer tun genau das; mit Pufferung liest
der Proxy zudem bis zu 1 GB voraus und wartet dann. DSMs eigener Webserver ist
ab 0.5.28 im Paket entsprechend eingestellt.

## 5. Firewall

Die DSM-Firewall wird **nicht** automatisch geändert. Der Dienst
„DS Video Revival“ ist in der Firewall-Dienstliste auswählbar (Port 5180).
Wer den Port der Weboberfläche ändert oder die Jellyfin-Schnittstelle nutzt,
erlaubt bei aktiver Firewall zusätzlich diesen Port (Jellyfin: TCP 8096,
Suche im Heimnetz UDP 7359).

## Dateien

| Pfad | Inhalt |
|---|---|
| `/var/packages/dsvideorevival/var/config.json` | Konfiguration |
| `…/var/library.json` | Bibliotheksindex und Wiedergabepositionen |
| `…/var/sessions.json` | Sitzungen (nur SHA-256-Hashes der sids) |
| `…/var/unhandled.json` | nicht implementierte Client-Aufrufe (nur Parameternamen) |
| `…/var/dsvr.log` | Protokoll (rotiert bei 5 MB) |
| `…/var/offline/` | Offline-Umwandlungen (MP4-Dateien, werden nach 7 Tagen gelöscht) |
| `…/var/jellyfin.json` | Jellyfin-Schnittstelle: angemeldete Geräte (nur SHA-256 der Tokens), Favoriten, Ansichtseinstellungen der Apps |

## Update / Rollback / Deinstallation

- Update: neues `.spk` manuell installieren; `var/` bleibt erhalten.
- DSM-Updates (Firmware der Synology) wie gewohnt einspielen: DS Video Revival
  muss dafür weder deinstalliert noch neu installiert werden; das Paket startet
  danach von selbst, die Weiterleitung für die Apps bleibt bestehen.
- Rollback: älteres `.spk` installieren (Indexformat ist versioniert; bei
  Inkompatibilität wird der Index gesichert und neu eingelesen).
- Deinstallation entfernt Paket und `var/`. Mediendateien werden nie verändert.

## Benutzerrechte (ab 0.5.0)

**Wer sich anmelden darf** (App und Weboberfläche): DSM → Systemsteuerung →
Anwendungsberechtigungen → „DS Video Revival“ → Bearbeiten. Das Paket fragt
bei jeder Anmeldung (und danach alle 15 Minuten) bei DSM nach, ob der Benutzer
die Berechtigung hat (`SYNO.Core.Desktop.Initdata` → `AppPrivilege`, nicht
offiziell dokumentiert). Ohne Berechtigung wird die Anmeldung mit Code 402
(„Permission denied“) abgewiesen. Liefert DSM die Angabe nicht, wird nicht
abgewiesen, sondern im Protokoll vermerkt („Anwendungsberechtigung nicht prüfbar“).

**Aussperrschutz:** DSM-Administratoren werden nie abgewiesen und sehen immer
alle Inhalte (Freigaben und Altersgrenzen gelten für sie nicht).

**Wer was sieht** (Weboberfläche → Benutzerrechte, nur Administratoren):
- Eigene Gruppen: aus den DSM-Benutzern zusammenstellen, bearbeiten, löschen
  (unabhängig von den DSM-Gruppen; nutzbar in Freigaben und Altersgrenzen).
- Medienordner freigeben: ohne Auswahl sehen alle den Ordner, sonst nur die
  angehakten Benutzer/Gruppen (lokale DSM-Gruppen laut `/etc/group`).
- Jugendschutz: Altersgrenze FSK 0/6/12/16/18 je Benutzer oder Gruppe, optional
  „Titel ohne FSK-Angabe sperren“. Benutzerregel vor Gruppenregel, sonst die
  strengste Gruppenregel. Ist das Konto unbekannt, gilt die strengste Regel.
- Die FSK stammt aus den Metadaten und lässt sich pro Titel in der
  Detailansicht von Hand setzen. Serienfolgen erben die FSK der Serie.
- Die Filter gelten serverseitig für App und Weboberfläche (Listen, Details,
  Bilder, Wiedergabe).

## Titel umbenennen und löschen (ab 0.5.15, nur Administratoren)

- **Angaben:** Mediathek → Titel öffnen → „Angaben“: Titel, Jahr, Beschreibung, Darsteller, Regie und Drehbuch (ab 0.7.3) lassen sich für Filme, Serien und Folgen ändern (Folgen über ✎ in der Folgenliste der Serie; auch in der TV-Mediathek). Die Felder zeigen die aktuellen Werte; was unverändert bleibt, bleibt automatisch. Die Angaben gelten in der Weboberfläche, den DS-video- und den Jellyfin-Apps und bleiben bei neuen Scans, neuen Metadaten und jedem Abgleich der TV-Mediathek erhalten. „Automatisch“ stellt alle Angaben aus Dateiname bzw. Metadaten wieder her.
- **Löschen:** Mediathek → Film/Heimvideo öffnen → „Titel löschen“. Ist für den freigegebenen Ordner der Papierkorb aktiv, werden die Videodateien dorthin verschoben, sonst endgültig gelöscht (die Oberfläche fragt vorher nach). Begleitdateien (Untertitel, Poster, .nfo) und der Ordner bleiben liegen.
- Zum Löschen braucht der Paketbenutzer `dsvideorevival` **Lesen/Schreiben** auf dem freigegebenen Ordner. Fehlt es, bietet die Oberfläche an, es zu setzen (andere Rechte bleiben unverändert), oder von Hand: Systemsteuerung → Freigegebener Ordner → Bearbeiten → Berechtigungen → „Systeminterner Benutzer“.
- Ordner und Dateien mit `#` oder `!` am Anfang werden eingelesen; ausgelassen werden nur Synology-Systemordner (`#recycle`, `#snapshot`, `@…`) und versteckte Ordner.

## Filter in der Mediathek (ab 0.7.3)

„Filter“ neben der Sortierung öffnet eine zweite Zeile mit Auswahlfeldern. Angeboten wird nur, was in der gerade gezeigten Bibliothek vorkommt und sie auch eingrenzt; die Zahl in Klammern nennt die Treffer. Die Auswahl gilt je Reiter und bleibt in diesem Browser gespeichert; „Zurücksetzen“ hebt sie auf.

- **Art** (Serien-Reiter, v.a. TV-Mediathek): Serien, Filme und Einzelsendungen (Abo mit einer einzigen Sendung ohne Serien-Metadaten), Live-TV (Livestreams und Senderlisten).
- **Genre** aus den Metadaten.
- **Sprache:** Deutsch, Originalton (nicht deutsch), Original mit Untertiteln (OmU), mit Untertiteln. Grundlage: Sprache der ersten Tonspur (FFmpeg-Analyse), „OmU“/„OV“/„Originalfassung“ im Titel oder Dateinamen, ARTE.FR; Untertitel eingebettet, als Datei daneben (.srt, .ass, .vtt …) oder aus der Mediathek. Ohne Sprachangabe gilt ein Titel als deutsch; eine Serie gilt als Originalfassung, wenn mehr als die Hälfte der Folgen eine ist und keine deutsche Tonspur hat.
- **Zeitraum** (Jahrzehnt), **Bewertung** (ab 6, 7 oder 8 – eigene, sonst IMDb bzw. TMDb) und **Bildqualität** (4K, Full HD, HD, SD; bei Serien die beste Folge).

## Bibliotheken und TV-Aufnahmen (ab 0.5.16)

- **Standardbibliotheken:** Filme, Serien, Heimvideos und TV-Aufnahmen. Jeder Medienordner gehört genau einer Bibliothek an (Medienordner → Spalte „Bibliothek“).
- **Eigene Bibliotheken** (z.B. „Dokus“, „Kinderfilme“): Medienordner → „Eigene Bibliotheken“ → Name und Typ eingeben → „Bibliothek anlegen“, danach Ordner zuordnen. Sie erscheinen als eigener Reiter in der Mediathek und als eigener Bereich in den DS-video-Apps. Beim Löschen einer Bibliothek kommen ihre Ordner in die Standardbibliothek des Typs zurück; Dateien bleiben unberührt.
- **TV-Aufnahmen:** Ordner mit dem Typ „TV-Aufnahmen“. Bei Enigma2-Aufnahmen (VU+, Gigablue …, Dateiname `JJJJMMTT HHMM - Sender - Titel.ts`) werden Sender, Sendung und Aufnahmezeit erkannt; in den Apps gibt es dann auch die Ansichten nach Sender und nach Sendung.
- Wird ein Medienordner entfernt oder einer anderen Bibliothek zugeordnet, verschwinden bzw. wandern seine Titel beim anschließenden Einlesen (gespeicherte Wiedergabepositionen dieser Dateien gehen dabei verloren).

## Netzwerkordner: Medien anderer Geräte (ab 0.7.3)

Freigaben eines anderen Geräts (zweite NAS, PC, Mac …) per **SMB/CIFS** oder **NFS** als Medienordner einbinden.
DSM hängt die Freigabe ein, wie in File Station mit „Remote-Ordner einhängen“; DS Video Revival nutzt dafür die
DSM-Sitzung des angemeldeten Administrators. FTP, WebDAV und AFP gehen nicht – DSM hängt nur SMB/CIFS und NFS ein.

- **Medienordner → „Netzwerkordner hinzufügen …“** (nur Administratoren, Anmeldemodus „DSM“). „Geräte im Netzwerk
  suchen“ findet Geräte, die ihre Freigaben per Bonjour melden; sonst Name oder IP-Adresse eintragen.
- **Angaben:** Protokoll, Gerät, Freigabe (SMB: Name wie `Filme` oder `Filme/Serien`; NFS: Pfad wie
  `/volume1/Filme`), Benutzer und Passwort (nur SMB), freigegebener Ordner dieser NAS und ein neuer Ordnername
  darin (Einhängepunkt, muss leer sein), Bibliothek.
- **Ablauf:** Ordner anlegen → einhängen (DSM hängt ihn nach jedem Neustart wieder ein) → Leserecht für den
  Paketbenutzer, falls nötig → als Medienordner eintragen und einlesen. Liegt der Ordner schon in einem
  Medienordner, wird er mit diesem eingelesen.
- **Zugangsdaten** gehen nur an DSM, das sie für das automatische Einhängen speichert. DS Video Revival speichert
  und protokolliert sie nicht. Geändertes Passwort auf dem anderen Gerät: „Zugang ändern“.
- **NFS:** Auf dem anderen Gerät muss die Freigabe für die IP-Adresse dieser NAS erlaubt sein.
- **Gerät aus oder nicht erreichbar:** Die Titel bleiben in der Bibliothek (samt Wiedergabepositionen), der Ordner
  wird nicht durchsucht, unter „Medienordner“ steht „nicht erreichbar“, beim Einlesen ein Hinweis. Das gilt auch
  für Remote-Ordner, die in File Station in einen Medienordner eingehängt wurden.
- **„Trennen“:** DSM hängt die Freigabe aus, der Ordner kommt aus den Medienordnern, seine Titel verschwinden aus der
  Bibliothek. Der leere Ordner bleibt auf der NAS (in File Station löschbar); die Dateien auf dem anderen Gerät
  bleiben unberührt.

## Gruppen und Administratoren von DS Video Revival (ab 0.5.19)

- **Eigene Gruppen** (Benutzerrechte → Gruppen) gelten nur in DS Video Revival (Weboberfläche und DS-video-Apps), nie in DSM. Anlegen, Bearbeiten (Name, Mitglieder) und Löschen werden sofort gespeichert.
- **Administratoren von DS Video Revival** (eigener Abschnitt unter Benutzerrechte, nicht löschbar): Die Mitglieder haben in DS Video Revival alle Admin-Funktionen (Mediathek verwalten, Titel umbenennen/löschen, Benutzerrechte, Einstellungen) und sehen alle Inhalte, bekommen aber keine Rechte in DSM. DSM-Administratoren gehören immer dazu (Aussperrschutz). Funktionen, die DSM-Rechte brauchen (z.B. Lese-/Schreibrecht auf einen freigegebenen Ordner setzen), funktionieren weiterhin nur mit einem DSM-Administrator; sonst nennt die Oberfläche den Weg von Hand.
- DSM-Gruppen (z.B. administrators, users, video) werden hier nicht bearbeitet – eine Änderung würde auch die DSM-Rechte ändern. Sie lassen sich weiterhin bei Ordnerfreigaben und Altersgrenzen auswählen.
- Änderungen an den Administratoren stehen im Protokoll.

## Offline-Download und Offline-Umwandlung (ab 0.5.21)

- Dateien, die die App direkt abspielen kann (MP4/MOV mit H.264 und AAC-LC), lädt sie im Original herunter.
- Alle anderen (z.B. MKV, E-AC-3/AC-3/DTS-Ton, HEVC, Hi10) wandelt das Paket wie früher Video Station per **Offline-Umwandlung** in eine MP4-Datei (H.264 + AAC-LC) um; die App lädt sie nach Abschluss herunter. Voraussetzung: FFmpeg mit AAC-Encoder (Paket „ffmpeg7“); für Videoumwandlung zusätzlich ein H.264-Encoder.
- Qualitätsstufen (eigene Festlegung): **Hoch** bis 1080p (H.264 bis 1080p wird nur kopiert – schnell, nur der Ton wird umgewandelt), **Mittel** bis 720p/3 Mbit/s, **Niedrig** bis 480p/1,2 Mbit/s.
- Es läuft immer nur eine Umwandlung; weitere warten. Fertige Dateien liegen in `var/offline/` und werden nach 7 Tagen gelöscht. (Die App entfernt die Aufgabe schon vor dem Herunterladen; die Datei bleibt deshalb bis dahin abrufbar.)
- Protokoll: Zeilen mit `offline:` zeigen Anlegen, Start (kopiert/umgewandelt), Fertigstellung und Fehler.
- **Wer herunterladen darf** (ab 0.5.23): Benutzerrechte → Herunterladen („Alle“ oder ausgewählte Benutzer/Gruppen; Administratoren immer). Für alle anderen lehnt das Paket Download und Offline-Umwandlung ab und meldet der App die Offline-Umwandlung als nicht erlaubt. Den Download-Knopf blendet die App selbst nicht aus – der Download schlägt dann fehl (Protokoll: `download: Konto … darf nicht herunterladen`).


## Ordneransicht und Dateipfade (ab 0.5.24, nur DSM-Administratoren)

- Reiter **Ordneransicht**: alle Medien nach Medienordner und Unterordner gruppiert, mit Plakat, Titel und vollständigem Dateipfad; Suche nach Titel, Datei oder Ordner. Dateipfad anklicken öffnet den Ordner in der File Station (neues Fenster, DSM-Anmeldung nötig), „Ordnerpfad kopieren“ kopiert den Ordnerpfad.
- **Mediathek**: Jeder Titel hat oben rechts einen kleinen „Info“-Knopf; er zeigt den Dateipfad (bei Serien den Serienordner), Anklicken kopiert ihn.
- Ab 0.5.30 in der Ordneransicht: Filter nach Medienart (Alles, Filme, Serien, Heimvideos, TV-Aufnahmen), Ansicht „Nur Doppelgänger“ (gleicher Film laut TMDb, gleiche Folge oder mehrere Dateien desselben Titels, z.B. „Sample“ – mit Auflösung, Codecs, Laufzeit und Größe zum Vergleich) und „Löschen“ je Datei (Papierkorb der Freigabe, falls aktiv, sonst endgültig).
- Ab 0.5.31: Darf das Paket in einem Ordner nicht schreiben (z.B. von einem Download-Programm angelegte Unterordner wie „Sample“ mit eigenen Rechten), löscht es die Datei über DSM mit den Rechten des angemeldeten Administrators – wie in der File Station (SYNO.FileStation.Delete). Protokoll: `über DSM (File Station) gelöscht`.
- Ab 0.5.32: „Alle Doppelgänger löschen“ (je Titel bleibt die beste Datei: höchste Auflösung, dann längste Laufzeit, dann größte Datei – markiert mit „bleibt“); Teile mehrteiliger Filme (CD1/CD2, Part/Teil/Disc 1, 2 …) gelten nicht als Doppelgänger. Detailansicht: Auflösung und Dateigröße unter der Beschreibung.
- Ab 0.5.40: In der Ansicht „Nur Doppelgänger“ lässt sich jede Datei **ignorieren** – sie zählt dann dauerhaft nicht mehr als Doppelgänger (auch nach Neustart und erneutem Einlesen; gespeichert als Dateipfad in `config.json`, `dup_ignore`). Ignorierte Dateien stehen unten unter „Ignorierte Dateien“ und lassen sich dort mit „Wieder anzeigen“ zurückholen. „Alle Doppelgänger löschen“ lässt ignorierte Dateien unberührt.
- Ab 0.5.34: DVD-Ordner (`…/DISC_3/VIDEO_TS/VTS_01_2.VOB`) – jede VOB-Datei ist ein eigener Abschnitt ihrer Disc; verschiedene Discs bzw. Abschnitte gelten nicht als Doppelgänger, dieselbe Disc an zweiter Stelle derselben Serie schon. Teile wie „1von3“, „2 von 3“, „1of2“ zählen als Teile. Folgen ohne erkannte Folgennummer (S00E00) werden nicht miteinander verglichen.
- Beides sehen nur DSM-Administratoren – nicht die Mitglieder der Administratorengruppe von DS Video Revival und keine normalen Benutzer.

## Ansicht „Nach Ordner“ in den Apps (ab 0.5.25)

- Oben stehen die Medienordner der Bibliothek. Ein Ordner zeigt beim Antippen alle Medien darin samt Unterordnern als eine Liste – ohne Durchklicken, mit Titel und Plakat wie unter „Alle“ (Folgen als „Serie – S01E02“).
- Ab 0.5.26 zeigen die Ordnerkacheln statt des Ordnersymbols bis zu 4 Plakate aus dem Ordner (zufällig gewählt, bei jedem Öffnen bzw. Aktualisieren andere; Serien je einmal). Ordner ohne Plakate behalten das Symbol.
- Ab 0.7.3 zeigen **Privatvideos** die echte Ordnerstruktur: Ein geöffneter Ordner listet seine Unterordner (sofern Videos darin liegen, mit Anzahl und Plakat-Vorschau) zum Weiteröffnen und darunter die Videos, die direkt in ihm liegen. Filme, Serien und TV-Aufnahmen bleiben bei der Liste ohne Durchklicken.

## „Zuletzt gesehen“ in den Apps (ab 0.5.38)

- Zeigt nur Titel, die das angemeldete Konto angesehen hat, zuletzt gesehene zuerst – Filme, Heimvideos, TV-Aufnahmen und Serien (Serien mit angesehenen Folgen). Vorher erschienen dort alle Titel.
- „Zuletzt hinzugefügt“ bei Serien sortiert nach der neuesten Folge.

## Nur eine Verbindung gleichzeitig und Verbindungen (ab 0.5.33)

- **Benutzerrechte → Nur eine Verbindung gleichzeitig:** ausgewählte Benutzer bzw. Gruppen können mit ihrem Konto nicht auf mehreren Geräten gleichzeitig schauen. Eine Verbindung ist eine Anmeldung – je App bzw. Browser eine; die Weboberfläche zählt mit (Mediathek). Administratoren sind ausgenommen.
- Die erste aktive Verbindung hat Vorrang. Jede weitere sieht in der App leere Listen und kann nichts abspielen oder herunterladen; die Weboberfläche zeigt einen Hinweis. Frei wird der Platz, wenn auf dem ersten Gerät 5 Minuten lang nichts mehr läuft (auch keine Wiedergabe), es sich abmeldet oder getrennt wird. Danach in der App einfach die Liste aktualisieren. Eine pausierte Wiedergabe kann nach 5 Minuten den Platz verlieren – läuft dann auf einem anderen Gerät etwas, setzt sie nicht mehr fort.
- **Verbindungen** (Reiter, nur Administratoren): Konto, Gerät (aus der App- bzw. Browserkennung, z.B. „Android TV · <Modell>“, „iOS“, „Browser · Chrome (Windows)“), Adresse, Zustand (spielt ab, aktiv, ruhend, gesperrt) und zuletzt gestarteter Titel aller Verbindungen der letzten 30 Minuten; aktualisiert sich alle 10 Sekunden.
- **Trennen** meldet die Verbindung ab (die Sitzung bleibt auch nach einem Paketneustart ungültig) und bricht eine laufende Wiedergabe bzw. einen Download ab. Apps mit gespeichertem Passwort können sich danach neu anmelden – dauerhaft sperren lässt sich ein Konto in DSM unter Systemsteuerung → Anwendungsberechtigungen.
- Ab 0.5.38: **Ruhezeit** einstellbar (Benutzerrechte, 1–240 Minuten, Standard 5). **Trennen mit Sperre** (Verbindungen → „Beim Trennen zusätzlich sperren“: 15 Min. bis 24 Std.): Das Gerät – dieses Konto auf diesem Gerät und dieser Adresse – sieht bis zum Ende der Sperre keine Medien, auch nach erneuter Anmeldung; andere Geräte bleiben frei. Gesperrte Geräte stehen unter „Gesperrte Geräte“ und lassen sich vorzeitig freigeben. Sperren gelten bis zum nächsten Neustart des Pakets.
- Protokoll: `verbindungen: "konto" ist schon auf … aktiv – … sieht keine Medien`, `… – jetzt … (vorher …, ruhte seit …)` und `… hat die Verbindung von "konto" getrennt`.

## Sprache der Weboberfläche (ab 0.6.6)

- Oben rechts neben dem Benutzernamen: **Automatisch**, **Deutsch** oder **English**.
- „Automatisch“ richtet sich nach der Sprache des Browsers bzw. des Betriebssystems: Deutsch, wenn diese Deutsch ist, sonst Englisch.
- Die Wahl gilt je Browser (gespeichert im Browser) und gleich auf der Anmeldeseite. Die Sprache der Inhalte – Beschreibungen, Titel aus den Metadaten – stellt man getrennt davon unter Einstellungen → „Sprache der Inhalte (Metadaten)“ ein. Die Menüs der DS-video-Apps folgen der Sprache des Geräts.

## Port der Weboberfläche und Neustart (ab 0.6.6, Administratoren)

- Einstellungen → **Weboberfläche** → „Port der Weboberfläche“ (Standard 5180, erlaubt 1024–65535, nicht 5000/5001 und kein schon belegter Port).
- Die Änderung wird nach einem **Neustart** wirksam: Einstellungen → **Neustart** → „DS Video Revival neu starten“. Die Weboberfläche wechselt danach selbst zum neuen Port; dort neu anmelden. Laufende Wiedergaben brechen beim Neustart ab, eine laufende Offline-Umwandlung beginnt danach von vorn.
- Der Eintrag im DSM-Hauptmenü öffnet die Weboberfläche über die DSM-Adresse (`…/dsvr/`) und ist vom Port unabhängig. Nur wenn DSMs Weiterleitung fehlt, nutzt er direkt den eingestellten Port.
- Die DS-video-Apps sind davon nicht betroffen: Sie verbinden sich weiter über die DSM-Adresse. Intern nutzt DSMs Webserver dafür immer 127.0.0.1:5180.
- Bei aktiver DSM-Firewall den neuen Port erlauben.
- Der Neustart lässt sich auch ohne Portänderung nutzen, z.B. nach einem FFmpeg-Update.

## Jellyfin-Apps (ab 0.6.6)

Infuse, Swiftfin, Jellyfin für Android TV, Findroid und Streamyfin können die Mediathek über die eingebaute Jellyfin-Schnittstelle nutzen – mit denselben Rechten und Wiedergabepositionen. Einschalten unter Einstellungen → Jellyfin-Schnittstelle; Adressen, Quick Connect und angemeldete Geräte stehen danach im Reiter **Jellyfin-Apps**. Ausführlich: [jellyfin.md](jellyfin.md).

## TV-Mediatheken (ab 0.6.9)

Sendungen der öffentlich-rechtlichen Mediatheken (ARD, ZDF, arte, 3sat, KiKA, Phoenix, die Dritten, ORF, SRF u.a.) lassen sich abonnieren. Die Folgen erscheinen als Serien in einer eigenen Bibliothek „TV-Mediathek“ – in den DS-video-Apps, den Jellyfin-Apps und in der Mediathek der Weboberfläche – und laufen direkt von den Servern der Sender. Heruntergeladen wird nichts.

1. Weboberfläche → Reiter **TV-Mediatheken** → „TV-Mediatheken einschalten“.
2. Unter „Sendung suchen und abonnieren“ einen Begriff eingeben (z.B. „Tatort“). Die Treffer stehen je Sender und Sendung mit Anzahl und neuester Folge da. „Abonnieren“ speichert das Abo sofort und lädt die Folgen.
3. Je Abo einstellbar: Name der Serie, „Titel enthält“ (nur passende Folgen), Mindestlänge in Minuten (blendet Trailer und Ausschnitte aus), „Nur letzte Tage“.
4. Wer die Sendungen sieht: Reiter **Benutzerrechte** → „TV-Mediatheken erlaubt für“ („Alle“ = jeder angemeldete Benutzer, Administratoren immer).

Hinweise:
- Die Liste kommt von [MediathekViewWeb](https://mediathekviewweb.de/) (Filmliste von MediathekView) und wird alle 3 Stunden abgeglichen; „Jetzt aktualisieren“ gleicht sofort ab.
- Staffel und Folge je Serie einheitlich, wie beim Sender: Beim ZDF fragt DS Video Revival die offizielle Staffel und Folge in der ZDF-Mediathek ab (z.B. „Die Bergretter“: Staffel 18, Folge 1 …; einmal je Sendung, auf der NAS zwischengespeichert), sonst gilt Staffel/Folge aus dem Titel (z.B. „S12/E08“, bei der ARD üblich). Trägt mindestens die Hälfte der Sendungen einer Serie eine solche Nummer, gilt sie; Sendungen ohne Nummer (Trailer, Extras) stehen in Staffel 0 (DS video: „Sonderfolgen“). Sonst ist die Staffel das Jahr der Ausstrahlung, und die Folgen werden in Sendefolge ab 1 gezählt – nie gemischt, damit keine Serie „Staffel 18“ neben „Staffel 2025“ hat. Mehrteiler („Aus Angst (1)“, „(2)“) stehen dann direkt hintereinander in der Staffel des ersten Teils. Livestreams bekommen keine Nummer. Steht dieselbe Sendungsseite zweimal in der Filmliste (z.B. mit Zusatz im Titel), erscheint sie nur einmal.
- **Reihenfolge von Hand:** Mediathek → Serie der TV-Mediathek öffnen. ▲▼ schiebt eine Folge in ihrer Staffel eine Stelle nach oben bzw. unten. Über ✎ lassen sich unter „Angaben“ Staffel und Folge setzen, auch in eine andere Staffel; ist der Platz belegt, rücken die folgenden Folgen eine Nummer weiter. Die festgelegten Plätze gelten in allen Apps und bleiben bei jedem Abgleich erhalten (neue Folgen auf einem belegten Platz kommen ans Ende der Staffel); „Reihenfolge automatisch“ hebt sie für die Serie wieder auf. Für Senderlisten und Livestreams gibt es das nicht.
- Weboberfläche, DS-video- und Jellyfin-Apps zeigen die neueste Staffel oben, darin die Folgen ab 1 (wie weit die Apps die Reihenfolge des Servers übernehmen, entscheidet die App).
- Livestreams (Thema „Livestream“ abonnieren) und Sendungen, die als HLS-Liste vorliegen, spielt der Player direkt vom Sender – ohne FFmpeg. Sie lassen sich nicht herunterladen.
- Fassungen mit Audiodeskription und Gebärdensprache werden ausgeblendet (abschaltbar). Dieselbe Folge auf mehreren Sendern bzw. als Wiederholung innerhalb von zwei Tagen erscheint nur einmal (bevorzugt in HD).
- Abgelaufene Sendungen verschwinden beim nächsten Abgleich, mit ihnen die Wiedergabeposition.
- Qualität: HD (Standard, sonst die nächstbeste), Standard oder Niedrig. Die DS-video-Apps bekommen die Sendung als HLS (Bild unverändert, dafür ist FFmpeg nötig), Jellyfin-Apps und Browser spielen die MP4-Datei meist direkt ab; sie läuft über DS Video Revival, damit Spulen und Rechte funktionieren.
- Serien bekommen Plakat und Beschreibung über die normale Metadaten-Suche (Serienname), gleich nach dem Abgleich. Passt der Treffer nicht: Serie in der Mediathek der Weboberfläche öffnen → „Zuordnen“. Die Folgen behalten Titel und Beschreibung aus der Mediathek.
- Findet die Suche kein Plakat (häufig bei neuen Doku-Reihen), nimmt DS Video Revival das Bild des Senders: beim ZDF das der Serienseite, sonst das Vorschaubild der neuesten Folge. Es wird als Plakat im Hochformat abgelegt (mit FFmpeg; das breite Bild bleibt ganz sichtbar).
- Folgen bekommen das Vorschaubild, das die Sendungsseite des Senders angibt (z.B. ARD- und ZDF-Mediathek). Es wird einmal geholt (im Hintergrund, nach und nach) und mit FFmpeg auf 960 Pixel Breite verkleinert. Seiten ohne Bild werden nach zwei Tagen erneut gefragt. Bilder abgelaufener Sendungen werden gelöscht.
- Löschen geht nicht über die Mediathek, sondern durch Entfernen des Abos.

### Eigene Senderliste (M3U/M3U8)

Statt einzelner Sendungen lässt sich auch eine eigene Liste mit Livestreams (IPTV) hochladen, z.B. eine Liste der öffentlich-rechtlichen Sender.

1. Reiter **TV-Mediatheken** → „Senderliste hochladen (M3U/M3U8)“: Namen eingeben (z.B. „Live-TV“), Datei wählen, „Hochladen“. Das Abo wird gleich gespeichert und abgeglichen; die TV-Mediatheken schalten sich dabei ein.
2. Die Sender erscheinen mit ihrem Namen als Einträge einer Serie mit diesem Namen in der „TV-Mediathek“, in der Reihenfolge der Liste. Staffel und Folge zeigen die Apps dafür nicht (DS video: Staffel/Folge 0, deshalb unter „Sonderfolgen“ bzw. bei Android TV „Specials“ – eine Überschrift zeigt DS video immer; die Jellyfin-Weboberfläche lässt die Staffelauswahl weg).
3. Je Liste einstellbar: Name der Serie, „Name enthält“ (nur passende Sender, z.B. „HD“) und die Receiver-Weboberfläche (OpenWebif, für Programm und Picons): Rechner (leer = aus den Stream-Adressen der Liste), Port (leer = 80), Benutzer und Passwort (nur, wenn OpenWebif eine Anmeldung verlangt; das Passwort zeigt die Weboberfläche nur verdeckt). Eine eingefügte Adresse wie `http://root:passwort@192.168.178.20:8080` wird auf die Felder verteilt. „Verbindung testen“ prüft die Angaben (auch ungespeichert) und zeigt die laufende Sendung des ersten Receiver-Senders oder den Grund für den Fehler. „Liste ersetzen“ lädt eine neue Fassung: Die Reihenfolge der neuen Liste gilt, fehlende Sender verschwinden. „Entfernen“ und „Speichern“ löscht die Serie.

Laufendes Programm: Livesender zeigen in DS video und Jellyfin als Beschreibung die laufende Sendung („Jetzt 20:15–21:45: …“, Text, „Danach …“). Öffentlich-rechtliche Sender (Das Erste, ZDF, 3sat, arte, KiKA, phoenix, ONE, tagesschau24, ARD-alpha, ZDFinfo, ZDFneo und die Dritten) kommen aus den Programmdaten von ARD und ZDF – wie in der App „Zapp“ von MediathekView –, übrige Sender einer Senderliste vom Receiver (OpenWebif). Als Bild zeigen alle Livesender ihr Senderlogo (ab 0.7.3 auch die Livestreams aus der TV-Mediathek – nicht mehr das Bild der laufenden Sendung). Das Logo wird wie bei Senderlisten bei tv-logos und iptv-org gesucht: öffentlich-rechtliche Sender über ihre Programmzuordnung („ARD ONE Livestream“ → ONE, „ARD Tagesschau Livestream“ → tagesschau24), sonst nach dem Namen („HR Livestream“ → HR) bzw. dem Sender laut Mediathek. Ohne passendes Logo bleibt der Livestream ohne Bild (das Bild der Sendungsseite zeigt meist die laufende Sendung); es wird später erneut gesucht. Eine Serie nur aus Livestreams (z.B. Abo „ARD Live“ auf die Livestreams von Das Erste, ONE, tagesschau24 und ARD-alpha) bekommt ein einziges Logo als Cover und Banner: das zu ihrem Namen („ARD Live“ → ARD), sonst das des ersten Senders – kein Mosaik wie bei Senderlisten. Sie zeigt als Beschreibung die laufende Sendung (unter „Cover und Banner“ Hochgeladenes hat Vorrang). Für Serien nur aus Sendern gibt es keine Metadaten-Suche – der Name ist frei gewählt, eine Suche fände fremde Serien. Im Reiter „TV-Mediatheken“ steht je Abo, wie viele Sender ein laufendes Programm haben, und gegebenenfalls warum es fehlt. DS video auf dem iPhone zeigt in der Folgenübersicht die Bilder, die es einmal geladen hat; ein neues Senderlogo erscheint dort erst in der Ansicht des Senders.

Hinweise:
- Gelesen werden `#EXTINF`-Einträge mit Name, `tvg-logo` und `group-title` (steht als Beschreibung). Übernommen werden Adressen mit http/https (auch im Heimnetz, z.B. vom Sat-Receiver), höchstens 1000 Sender, Datei bis 16 MB. Adressen wie `rtsp://` oder `udp://` können die Apps nicht abspielen und werden übersprungen. Eine einzelne HLS-Liste mit Segmenten (ein Stream statt einer Senderliste) wird abgelehnt.
- HLS-Adressen gehen unverändert an den Player, der die Teile direkt von der Quelle lädt (auch ohne „.m3u8“ in der Adresse, am Inhalt erkannt).
- Ab 0.7.3: `#EXTVLCOPT:program=…` (Receiver, die mehrere Programme in einem Strom senden, z.B. PCTV Broadway) wählt Bild und Ton dieses Programms; Frequenzangaben hinter dem Namen („Das Erste HD @ 11493 MHz“) entfallen. Bei Livestreams merkt sich DS Video Revival, was FFmpeg über das Bild meldet: Sender mit Bild in Vollbildern (H.264, z.B. 720p der öffentlich-rechtlichen HD-Sender) laufen ab dem zweiten Start ohne Neukodieren – das entlastet die NAS. Umgewandelt wird per VAAPI (Intel-Grafik), falls vorhanden, sonst mit der CPU. Schafft die NAS das nicht in Echtzeit (Bild ruckelt), steht das nach einer knappen Minute im Protokoll und ab dem nächsten Sender wird sparsam umgewandelt (bis 720p, 25 Bilder/s); Einstellungen → „Live-TV umwandeln“: automatisch, volle Qualität oder sparsam. Kommt schon der Strom zu langsam an, nennt das Protokoll Netzwerk oder Receiver als Ursache. Die Weboberfläche zeigt bei Sendern das laufende Programm („Jetzt …“, „Danach …“). Spielt VLC eine Live-HLS-Liste, startet sie etwas später (ca. 12 s statt 5 s): VLC braucht mehr Vorrat, sonst stockt das Bild.
- **DS video auf Android TV** (ab 0.7.3): Sender einer Senderliste gehen als Original-Strom direkt an den Player (VLC & Co.) – ohne HLS, ohne Puffern, mit Originalton; bei `#EXTVLCOPT:program=…` nur dieses Programm. Spielt der eingebaute Player des Fernsehers den Strom nicht ab: Einstellungen → „Live-TV … direkt an den Player“ ausschalten (dann HLS).
- **PCTV Broadway** (ab 0.7.3, Versuch): Die exportierte Senderliste lässt sich direkt hochladen. Programmdaten der Privatsender kommen vom Broadway selbst (`/TVC/user/data/epg`, Sendernummer aus `/TVC/user/data/tv/channels`, Anmeldung aus der Liste), öffentlich-rechtliche wie sonst von ARD/ZDF. Beim Broadway mit LAN und WLAN die Liste mit der LAN-Adresse nehmen.
- Andere Livestreams (z.B. MPEG-TS vom Sat-Receiver) laufen in DS video, den Jellyfin-Apps und der Weboberfläche als Live-HLS über FFmpeg: Das Bild wird in Vollbilder umgerechnet und als H.264 kodiert (HD-Sender senden 1080i, iPhone und iPad zeigen solche Halbbilder nicht an), der Ton der besten Spur wird zu AAC. Das Bild kommt nach rund 5 Sekunden. Je laufendem Sender ist das eine Umwandlung (zählt bei „Gleichzeitige Umwandlungen“). Fordert eine App „raw“ an, geht der Strom unverändert durch.
- Verschlüsselte Sender (z.B. HD+) liefert der Receiver nur entschlüsselt, wenn er sie entschlüsseln kann (CI-Modul oft nur für den gerade eingeschalteten Sender). Kommt kein Bild, steht nach 20 Sekunden die Meldung von FFmpeg im Protokoll.
- Livestreams (`#EXTINF:-1`) speichern keine Wiedergabeposition und lassen sich nicht herunterladen; Einträge mit Laufzeit (Abruf) behalten ihre Position. In den DS-video-Apps steht bei Livestreams als Laufzeit 24:00:00 – sonst fragen die Apps nach jedem Zurückgehen „Nächstes Video … wiedergeben?“.
- Logos aus der Liste werden zu Vorschaubildern (mittig auf einem 16:9-Bild, mit FFmpeg; dunkle Logos auf hellem Grund). Fehlt das Logo (oder lässt es sich nicht laden) und ist der Strom von einem Enigma2-Receiver (`http://box:8001/1:0:19:…`), holt DS Video Revival dessen Picon über OpenWebif (`http://box/picon/1_0_19_….png`, auch mit Diensttyp 1 und nach dem Sendernamen). Sonst sucht es das Logo nach dem Sendernamen bei [tv-logo/tv-logos](https://github.com/tv-logo/tv-logos) (Logos für dunklen Hintergrund) und in der freien Senderdatenbank von [iptv-org](https://github.com/iptv-org/api) (Daten CC0): Zusätze wie „HD“ oder „DE:“ zählen nicht, „Pro 7“ = „ProSieben“, „Kabel 1“ = „kabel eins“, Regionalfenster („WDR HD Köln“) bekommen das Logo des Senders. Der Index der Namen liegt im Datenordner (`cache/senderlogos.json`) und wird wöchentlich erneuert (tv-logos notfalls über den Spiegel jsDelivr). Im Reiter „TV-Mediatheken“ steht je Liste, wie viele Sender ein Logo haben und warum Logos fehlen; fehlende Logos werden stündlich erneut versucht, mit „Jetzt aktualisieren“ sofort. Die Serie bekommt Plakat und Banner aus den Logos der ersten Sender (unter „Cover und Banner“ Hochgeladenes hat Vorrang); Sender ohne Logo zeigen ein neutrales Bild.
- Für die Serie wird keine Metadaten-Suche gemacht, weil der Name frei gewählt ist. Ein Plakat lässt sich unter „Cover und Banner“ setzen.
- Im Browser (Weboberfläche) spielt nicht jede Quelle: Browser laden über eine HTTPS-Seite keine `http://`-Adressen, und Teile eines Streams von fremden Rechnern werden nur von bekannten Sendernetzen geladen. Die DS-video- und Jellyfin-Apps betrifft das nicht.
- Die Liste liegt im Datenordner des Pakets (`playlists`) und bleibt bei Updates erhalten.

## Übernahme aus Video Station (ab 0.6.9)

Siehe [migration.md](migration.md).
