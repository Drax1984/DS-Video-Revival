# Versionsverlauf

Installationspakete: [Releases](../../releases). Welches Paket für welche NAS: [README](README.md#welches-paket-für-welche-synology).

## 0.7.3 – 25.12.2026

- **FFmpeg 7 fehlt? Erklärung und Installation nach Zustimmung:** DS Video Revival lässt sich jetzt auch ohne
  FFmpeg installieren – bisher brach das Paket-Zentrum ohne eingetragene SynoCommunity-Paketquelle kommentarlos ab.
  Der Einrichtungsassistent erklärt, wofür FFmpeg 7 gebraucht wird. Fehlt es, zeigt die Weboberfläche (Mediathek,
  Status, TV-Mediatheken) „FFmpeg 7 installieren …“: Nach Zustimmung lädt die NAS das Paket aus dem Katalog der
  SynoCommunity (passend zu Plattform und DSM-Version) und installiert es über das Paket-Zentrum, mit der
  DSM-Anmeldung des Administrators; danach wird FFmpeg ohne Neustart eingebunden. Klappt das nicht, steht der Weg
  von Hand daneben. Auch von Hand installiertes FFmpeg wird nach spätestens einer Minute gefunden.
- **Netzwerkordner:** Unter „Medienordner“ lassen sich Freigaben anderer Geräte (zweite NAS, PC, Mac …) per SMB/CIFS
  oder NFS einbinden – mit Gerätesuche (Bonjour), Einhängen über DSM (`SYNO.FileStation.Mount`, wie File Station →
  „Remote-Ordner einhängen“, automatisch nach Neustart), Leserecht und Eintrag als Medienordner in einem Schritt.
  Zugangsdaten gehen nur an DSM; DS Video Revival speichert und protokolliert sie nicht. „Zugang ändern“ und
  „Trennen“ je Netzwerkordner. Siehe [Installation](docs/installation.md#netzwerkordner-medien-anderer-geräte-ab-073).
- **Schutz bei ausgeschaltetem Gerät:** Ist ein eingehängter Netzwerkordner nicht eingehängt oder antwortet das Gerät
  nicht (SMB 445/139, NFS 2049), wird er nicht durchsucht und seine Titel bleiben erhalten – bisher hätte das
  nächste Einlesen sie samt Wiedergabepositionen entfernt. Gilt auch für in File Station eingehängte Remote-Ordner
  und allgemein für Unterordner mit Lesefehlern.
- **Filter in der Mediathek (Weboberfläche):** „Filter“ neben der Sortierung – Art (Serie, Film/Einzelsendung,
  Live-TV), Genre, Sprache (Deutsch, Originalton, OmU, mit Untertiteln), Zeitraum, Bewertung und Bildqualität. Es
  erscheint nur, was in der Bibliothek vorkommt; die Auswahl bleibt je Reiter im Browser gespeichert.
- **Regie und Drehbuch von Hand:** Unter „Angaben“ lassen sich jetzt auch Regisseur und Autor für Filme, Serien
  und Folgen ändern – gilt wie die übrigen Angaben auch in den DS-video- und Jellyfin-Apps.
- **Umwandlung je Zugang ein-/ausschalten:** Unter Einstellungen → „Wiedergabe und Umwandlung“ lässt sich die
  Umwandlung (Transkodierung und Umverpacken mit FFmpeg) für Weboberfläche, DS-video-Apps und Jellyfin-Apps
  getrennt abschalten; dann geht immer die Originaldatei an den Player. Ein Schieberegler legt fest, ab welcher
  Dateigröße umgewandelt wird (kleinere Dateien: Original). Siehe [Installation](docs/installation.md#3b-ffmpeg-für-mkvaviac3dts).
- **Weboberfläche: anderer Player.** ▶ fragt „Abspielen mit“ – hier im Browser oder mit einem anderen Player:
  Android-App-Auswahl bzw. VLC, auf iPhone/iPad VLC oder Infuse, auf dem Mac IINA, sonst Playlist-Datei (.m3u)
  für den Standard-Player; „Adresse kopieren“ überall. Die Wahl lässt sich je Browser merken („Player“ über der
  Mediathek), „Anderer Player …“ im Wiedergabefenster wechselt. Scheitert die Direktwiedergabe im Browser, steht
  der Knopf neben „Umwandeln“.
- **DS video, Privatvideos „Nach Ordner“:** echte Ordnerstruktur – Unterordner zum Öffnen, darunter die Videos des
  Ordners. Filme, Serien und TV-Aufnahmen bleiben unverändert (eine Liste ohne Durchklicken).
- **Live-TV direkt an den Player:** DS video auf Android TV bekommt Sender einer Senderliste jetzt als Original-Strom
  (wie die Senderliste direkt in VLC) – ohne Umweg über HLS, ohne Puffern, mit Originalton (z.B. AC-3 5.1). Sendet
  der Receiver mehrere Programme in einem Strom (PCTV Broadway, `#EXTVLCOPT:program=…`), geht nur das gewählte
  Programm weiter (Pakete gefiltert, nichts umgewandelt). Einstellung „Live-TV … direkt an den Player“ (Standard an);
  aus = HLS für den eingebauten Player des Fernsehers wie bisher. „Anderer Player …“ in der Weboberfläche reicht
  Sender ebenso direkt weiter.
- **Live-TV mit VLC stockt:** VLC (auch als Player der DS-video-App) lädt bei Livestreams weder das neueste noch die
  beiden ältesten Segmente der Liste und will mindestens 6 s Vorrat. Mit dem schnellen Start nach 2 Segmenten blieb
  VLC dauerhaft ohne Vorrat und stockte immer wieder. Für VLC geht die Liste jetzt erst mit 6 Segmenten raus
  (Start ein paar Sekunden später, danach flüssig); andere Player starten wie bisher.
- **Live-TV ruckelt auf schwächeren NAS:** Livestreams nutzen zum Umwandeln jetzt VAAPI (Intel-Grafik), falls
  vorhanden, sonst wie bisher die CPU. Schafft die NAS das Umwandeln nicht in Echtzeit (gemessen an der
  erzeugten Spielzeit), steht das im Protokoll und ab dem nächsten Sender wird sparsam umgewandelt (bis 720p,
  25 Bilder/s). Neue Einstellung „Live-TV umwandeln“: automatisch, volle Qualität oder sparsam. Kommt der
  Strom selbst zu langsam an (Bild unverändert), meldet das Protokoll Netzwerk/Receiver als Ursache; die
  Bildangaben der Quelle stehen bei jedem Start im Protokoll.
- **Livestreams entlasten die NAS:** Bildangaben, die FFmpeg beim Livestream meldet, werden gemerkt – Sender mit
  Bild in Vollbildern (H.264, z.B. 720p der öffentlich-rechtlichen HD-Sender) laufen ab dem zweiten Start ohne
  Neukodieren. Schafft die NAS das Umwandeln nicht in Echtzeit, steht das im Protokoll.
- **Weboberfläche zeigt das laufende Programm:** Sender einer Senderliste und Livestreams zeigen „Jetzt 20:15–21:45 …“
  und „Danach …“ in der Senderliste und in der Ansicht des Senders.
- **Senderlisten von PCTV Broadway und anderen Receivern:** `#EXTVLCOPT:program=…` wählt Bild und Ton des
  Programms (FFmpeg nahm sonst Bild und Ton aus dem ganzen Transportstrom); Frequenz hinter dem Sendernamen
  („@ 11493 MHz“) entfällt – damit finden auch Programmdaten von ARD/ZDF und Logos den Sender. Programmdaten der
  übrigen Sender vom Broadway selbst (Versuch, Schnittstelle wie im Kodi-Addon pvr.pctv).
- **PCTV Broadway, Programmdaten:** Die Sendernummer kommt aus der Senderliste des Geräts
  (`/TVC/user/data/tv/channels`) – passt die Nummer aus der Adresse nicht, wird der Sender über den Namen gefunden.
- **Programm (EPG):** Broadway-Sender werden zuerst über den Namen zugeordnet (die Nummer aus der Adresse nur, wenn
  der Sender dort so heißt) – kein Programm eines fremden Senders mehr. Fehlt dem System die Zeitzone (Go rechnete
  dann in UTC), gilt die eingestellte Zeitzone: „Jetzt 20:15–21:45“ und das Protokoll zeigen Ortszeit.
- **Livestreams der TV-Mediathek mit Senderlogo:** Als Cover und Banner zeigen Livestreams aus den öffentlichen
  Mediatheken das Logo des Senders statt des Bildes der laufenden Sendung – wie die Sender einer Senderliste.
  Öffentlich-rechtliche Sender werden über ihre Programmzuordnung gefunden („ARD ONE Livestream“ → ONE, „ARD
  Tagesschau Livestream“ → tagesschau24), sonst nach dem Namen („HR Livestream“ → HR) bzw. dem Sender laut
  Mediathek (tv-logos, iptv-org). Ohne Logo bleibt der Livestream ohne Bild statt mit dem Bild der Sendungsseite.
  Serien aus Livestreams („ARD Live“, „MDR Live“) zeigen ein Logo – das zu ihrem Namen – statt eines Mosaiks. Die
  Beschreibung („Jetzt 20:15–21:45 …“) bleibt; Bilder der laufenden Sendungen werden nicht mehr geladen.
- **Behoben:** Der Tagesschau-Livestream zeigte das Programm des Ersten statt das von tagesschau24. Livestreams
  wurden mit jedem neuen Tag zu einer neuen Folge (Datum im Schlüssel) und waren bis zum nächsten Logo-Durchlauf
  ohne Bild.
- **Übernahme aus Video Station:** Das Export-Script legt die Datei jetzt im Datenordner des Pakets ab und übergibt
  sie dem Paket – vorher „Exportdatei nicht lesbar … permission denied“, weil im Medienordner die Windows-
  Berechtigungen (ACL) von DSM gelten. Nach dem Übernehmen wird sie gelöscht, „Abbrechen und Exportdatei löschen“
  beendet ohne Änderung. „Prüfen“ sagt, warum nichts passt (Bibliothek leer, Medienordner nicht lesbar – mit
  Abhilfe); zugeordnet wird zusätzlich nur über den Dateinamen, wenn er eindeutig ist (z.B. nach umbenannten Ordnern).
- **Behoben:** „Ordner hinzufügen …“ trug den gewählten Ordner seit 0.6.6 nicht ein (Skriptfehler nach dem
  Setzen des Leserechts).

## 0.7.2 – 08.12.2026

- **TV-Mediathek: Staffel und Folge wie beim Sender.** Beim ZDF fragt DS Video Revival die offizielle Staffel und
  Folge in der ZDF-Mediathek ab (`api.zdf.de/graphql`, `episodeInfo`; Zugang wie die ZDF-App). Bisher standen
  ZDF-Serien nach Jahren, weil die Filmliste dort keine Nummern im Titel führt – „Die Bergretter“ hatte „Staffel
  2026“ mit Folgen in anderer Reihenfolge als in der ZDF-Mediathek („Staffel 18, Folge 1 Stimmen der Vergangenheit,
  Folge 2 Fehltritt …“), dazu später gesendete ältere Folgen. Die Antwort wird je Sendung auf der NAS
  zwischengespeichert (`cache/mediathek-folgen.json`: gefundene Nummern 30 Tage, ohne Nummer 7 Tage), höchstens
  300 Abfragen je Abgleich, zehn Sendungen je Anfrage.
  - Offizielle Nummern gelten, wenn mindestens die Hälfte der Sendungen einer Serie eine trägt (vom Sender oder aus
    dem Titel, z.B. „(S12/E08)“ bei der ARD); bisher mussten es alle sein. Sendungen ohne Nummer (Trailer, Extras)
    kommen in Staffel 0 (DS video: „Sonderfolgen“), doppelte Nummern ans Ende ihrer Staffel. Ohne Nummern bleibt es
    bei Staffel = Jahr der Ausstrahlung.
  - Dieselbe Sendungsseite zweimal in der Filmliste (z.B. mit Zusatz im Titel) erscheint nur einmal (außer wenn
    Fassungen mit Audiodeskription und Gebärdensprache als eigene Folgen gezeigt werden).
- **TV-Mediathek: Reihenfolge von Hand.** In der Weboberfläche schiebt ▲▼ eine Folge in ihrer Staffel nach oben
  bzw. unten; unter „Angaben“ (✎) lassen sich Staffel und Folge setzen – ist der Platz belegt, rücken die folgenden
  Folgen eine Nummer weiter. Die Plätze gelten in allen Apps und bleiben bei jedem Abgleich erhalten; „Reihenfolge
  automatisch“ hebt sie für die Serie auf. Nicht für Senderlisten und Livestreams.

## 0.7.1 – 03.12.2026

- **TV-Mediatheken: eigene Senderliste (M3U/M3U8):** Im Reiter „TV-Mediatheken“ lässt sich eine IPTV-Liste
  hochladen und benennen. Die Sender erscheinen als Einträge einer Serie mit diesem Namen in der TV-Mediathek – in
  den DS-video-Apps, den Jellyfin-Apps und der Weboberfläche –, in der Reihenfolge der Liste.
  - Gelesen werden `#EXTINF`-Einträge (Name, `tvg-logo`, `group-title`) mit http/https-Adressen, höchstens 1000
    Sender, Datei bis 16 MB. `rtsp://`, `udp://` und relative Adressen werden übersprungen und gezählt.
  - Je Liste: Name der Serie, „Name enthält“ (Filter), „Liste ersetzen“ (neue Reihenfolge gilt, fehlende Sender
    verschwinden), „Entfernen“. Für die Serie wird keine Metadaten-Suche gemacht (frei gewählter Name).
  - Die Apps zeigen den Namen des Senders statt Staffel und Folge („S01E07“): DS video bekommt Staffel/Folge 0,
    Jellyfin keine Folgennummer, die Weboberfläche nur die Namen.
  - HLS-Adressen gehen unverändert an den Player (auch ohne „.m3u8“ in der Adresse, am Inhalt erkannt).
  - Andere Livestreams (z.B. MPEG-TS vom Sat-Receiver, `http://box:8001/…`) laufen in DS video, den Jellyfin-Apps
    und der Weboberfläche als echte Live-HLS-Liste: gleitendes Fenster aus 2-s-Segmenten, ausgeliefert ab zwei
    Segmenten (Bild nach rund 5 s), Ton der besten Spur mit Daten als AAC mit Ausgleich von Lücken und Zeitsprüngen.
    Das Bild wird in Vollbilder umgerechnet (yadif) und als H.264 neu kodiert (x264 „superfast“, ohne Verzögerung):
    HD-Sender senden 1080i, der Apple-Player zeigt solche Halbbilder nicht an (Ton ja, Bild schwarz). Die Umwandlung
    für Dateien (Liste ab Anfang) ließ das Bild nach ein paar Sekunden stehen, und der Ton lief auseinander; das
    iPhone spielt reines MPEG-TS gar nicht („Vorgang gestoppt“). Fordert eine App „raw“ an, geht der Strom
    unverändert durch. Kommt nach 20 s kein Bild, nennt das Protokoll die Meldung von FFmpeg (z.B. verschlüsselter
    Sender).
  - Livestreams speichern keine Wiedergabeposition und lassen sich nicht herunterladen. Die DS-video-Apps bekommen
    als Laufzeit 24 Stunden: Sie werten „Position über 95 % der Laufzeit“ als zu Ende gesehen und fragten bei
    Laufzeit 0 nach jedem Zurückgehen „Nächstes Video … wiedergeben?“ (belegt in der Android-App).
  - Logos aus der Liste werden zu Vorschaubildern der Sender (mittig auf einem 16:9-Bild, dunkel bzw. bei dunklen
    Logos hell). Fehlt das Logo oder lässt es sich nicht laden, kommt bei Strömen eines Enigma2-Receivers dessen
    Picon (OpenWebif, `/picon/<Dienstreferenz>.png`, auch mit Diensttyp 1 und nach dem Sendernamen), sonst das Logo
    nach dem Sendernamen – aus [tv-logo/tv-logos](https://github.com/tv-logo/tv-logos) (Logos für dunklen Hintergrund,
    Deutschland, Österreich, Schweiz, international; bei „HD“ im Namen die HD-Fassung) und aus der freien
    Senderdatenbank von [iptv-org](https://github.com/iptv-org/api) (CC0). „Pro 7 HD“, „DE: PRO 7 HD“ und
    „ProSieben HD“ finden dasselbe Logo, Regionalfenster („WDR HD Köln“) das des Senders. Der Namensindex wird
    wöchentlich erneuert; fehlt darin tv-logos (nicht erreichbar), wird er nach 30 Minuten erneut geladen, tv-logos
    dann auch über den Spiegel jsDelivr. Die Logo-Adressen nach dem Namen werden erst beim Laden der Bilder bestimmt
    (mit dem dann aktuellen Index) – nicht nur beim Abgleich alle drei Stunden. Senderlogos werden vor den übrigen
    Bildern geladen; antwortet ein Rechner nicht (z.B. Receiver ohne Weboberfläche auf Port 80), wird er nach dem
    ersten Versuch übersprungen. Fehlende Logos werden stündlich (Prüfung alle 30 Minuten), nach dem Start und mit
    „Jetzt aktualisieren“ sofort erneut versucht. Das Logo gilt auch für Sender, deren Folge von Hand zugeordnet
    wurde. Im Reiter „TV-Mediatheken“ steht je Senderliste, wie viele Sender ein Logo haben, und gegebenenfalls warum
    Logos fehlen (z.B. „Logo-Datenbank nicht geladen (…)“, „<Receiver> nicht erreichbar“); das Protokoll nennt je
    Durchlauf die Quellen.
  - Plakat der Serie aus den Logos der ersten sechs Sender (600×900) und Banner aus den ersten acht (1280×720), auf
    dunklem Grund, erneuert, wenn sich diese Logos ändern; hochgeladenes Cover bzw. Banner hat Vorrang. DS video auf
    dem iPhone lädt die Folgenbilder einer Serie erst nach deren Banner – bei der Senderliste ohne Banner fragte es
    kein einziges an, obwohl jede Folge `poster_mtime` meldete (eine Serie mit Banner lädt alle).
  - DS video: Jede Folge meldet ein Bild mit `poster_mtime` – Sender ohne Logo ein neutrales Bild (dunkel,
    angedeuteter Fernseher), andere Folgen ohne eigenes Bild das Plakat der Serie (das `getimage` schon bisher
    lieferte). Senderlogos gehen mit `Cache-Control: no-cache` hinaus; ein Bildabruf mit `type=tvshow` und der Kennung
    einer Folge liefert deren Bild. Das Protokoll nennt je App einmal die angefragten Felder der Senderliste und
    welches Bild geliefert wurde.
  - Laufendes Programm für Livesender (Senderlisten und Livestreams der TV-Mediathek): Beschreibung „Jetzt 20:15–21:45:
    Titel“, Untertitel, Text, „Danach …“ in DS video (summary) und Jellyfin (Overview). Öffentlich-rechtliche Sender
    über die Programmdaten von ARD (programm-api.ard.de/nownext) und ZDF (api.zdf.de/cmdm/epg, Zugang wie
    zapp-backend von MediathekView), übrige Sender einer Senderliste vom Receiver (OpenWebif,
    `/api/epgservicenow` und `/api/epgservicenext`). Livestreams der TV-Mediathek bekommen das Bild der laufenden
    Sendung als Cover und Banner (`Cache-Control: no-cache`); Sender einer Senderliste behalten ihr Logo. Besteht
    eine Serie nur aus einem Livestream (z.B. Abo „Arte“), zeigt auch die Serie die laufende Sendung: Beschreibung
    als Haupttext in DS video und Jellyfin, Cover (hochkant, unscharf aufgefüllt) und Banner – solange kein eigenes
    Bild hochgeladen ist. Geladen wird, sobald eine Sendung endet (Prüfung jede Minute, nach Fehlern nach 10
    Minuten, nach dem Speichern sofort); im Reiter „TV-Mediatheken“ steht je Abo „{n} mit laufendem Programm“ und
    gegebenenfalls der Grund, warum es fehlt (z.B. „Anmeldung bei … abgelehnt – Benutzer und Passwort prüfen“).
  - Neu je Senderliste: Receiver-Weboberfläche (OpenWebif) für Programm und Picons mit eigenen Feldern für Rechner
    (leer = aus den Stream-Adressen), Port (leer = 80), Benutzer und Passwort (optional; in der Weboberfläche nur
    verdeckt angezeigt, im Protokoll nie). Eine eingefügte Adresse wie `http://root:…@192.168.178.20:8080` wird auf
    die Felder verteilt. „Verbindung testen“ prüft OpenWebif (`/api/statusinfo`) und das Programm des ersten
    Receiver-Senders der Liste und nennt den Fehler verständlich (Verbindung abgelehnt, keine Antwort, Anmeldung
    abgelehnt, Port spricht HTTPS, kein OpenWebif).
  - Serien nur aus Sendern (Senderlisten, Livestreams der TV-Mediathek) bekommen keine Metadaten aus TMDb mehr; früher
    gefundene (z.B. „Phoenix Runde“ für das Abo „Phoenix“) werden beim nächsten Abgleich entfernt, von Hand
    zugeordnete bleiben.
  - Jellyfin-Weboberfläche (auch Jellyfin Mobile): Bei Senderlisten keine Staffelauswahl („Staffel 1“) mehr. In DS
    video bleibt die Überschrift „Sonderfolgen“ – die App gruppiert Folgen immer nach Staffel.
- **TV-Mediathek: Staffeln und Folgen einheitlich und in Sendefolge.** Je Serie gilt entweder Staffel/Folge aus dem
  Titel (nur wenn alle Sendungen sie tragen, ohne doppelte) oder Staffel = Jahr der Ausstrahlung mit Folgen ab 1 in
  Sendefolge – nicht mehr gemischt („Staffel 18“ neben „Staffel 2025“ bei den Bergrettern). Bisher war die neueste
  Sendung Folge 1. Mehrteiler („Aus Angst (1)“, „(2)“) stehen direkt hintereinander in der Staffel des ersten Teils;
  die Teilnummer am Ende des Titels entfällt („Goldrausch (1)“ → „Goldrausch“), die Teile bleiben getrennte Folgen.
  Weboberfläche, DS video und Jellyfin zeigen die neueste Staffel oben, darin Folge 1, 2, …; Weiterspielen in Jellyfin
  läuft von alt nach neu. Livestreams der Mediathek hatten „Staffel 1970“ (Sendezeit 0) – sie bekommen jetzt keine
  Nummer (wie Sender einer Senderliste).
- **Angaben von Hand: Titel, Jahr, Beschreibung, Darsteller** – für Filme, Serien und Folgen (auch TV-Mediathek) in
  der Detailansicht unter „Angaben“; Folgen über ✎ in der Folgenliste der Serie (dort mit Rückweg zur Serie). Gilt
  in der Weboberfläche, den DS-video- und Jellyfin-Apps und übersteht neue Metadaten und Abgleiche. Unverändert
  gespeicherte Felder bleiben automatisch; „Automatisch“ setzt alles zurück. Eine eigene Beschreibung hat Vorrang
  vor der laufenden Sendung bei Livesendern.
- **Android TV (DS video 1.1.8): Livestreams spielen nicht – App startete neu.** `get_track_info` lieferte für nicht
  analysierte Livestreams keine Videospur; die TV-App liest `video[0]` ohne Prüfung und stürzte nach dem Laden der
  Detailseite ab (Protokoll: kein Streaming-Aufruf, danach Bibliotheksliste). Jetzt kommt immer genau eine Videospur.
- **Android TV: Sender vom Sat-Receiver im Player der App.** Die TV-App fordert für solche Sender „raw“ an und gibt
  den Strom dann an einen fremden Player – der Player des Fernsehers scheitert am MPEG-TS des Receivers („Video kann
  nicht abgespielt werden“). Die App übernimmt das Format aus der Antwort: Sie bekommt jetzt „hls“ und spielt die
  Live-HLS-Liste (H.264 in Vollbildern, Ton AAC) in ihrem eigenen Player, wie DS video auf iPhone und iPad. Andere
  Apps, die „raw“ anfordern, bekommen den Strom weiter unverändert.
- **Zurück zur zuletzt gespielten Folge bzw. zum zuletzt gesehenen Sender.** Der Start eines Streams wird je Konto
  gemerkt und fließt in `last_watched` ein – auch bei Livesendern, die keine Position speichern. Die DS-video-App für
  Android springt damit in der Folgenliste zur Staffel und Folge bzw. zum Sender, der zuletzt lief, und markiert ihn
  (`TVShowEpisodeFragment.findLastWatchVideo`); bisher landete sie bei Sendern ganz oben. Gemerkt werden je Konto
  die letzten 300 Starts.
- **iPhone/iPad, Sender einer Senderliste: Platz in der Liste als Folgennummer.** DS video für iOS lädt nach dem
  Schließen die Serie neu und sucht die zuletzt gesehene Folge über ihre Nummer – mit Nummer 0 für alle Sender
  landete sie ganz oben, jetzt beim zuletzt gesehenen Sender. Die Kacheln zeigen dadurch „Episode n“ statt
  „Sonstige“. Android und Android TV bekommen weiter keine Nummer.
- **TV-Mediathek: Full HD, wo angeboten.** HLS-Listen der Sender (Livestreams, HLS-Sendungen, auch Sender einer
  Senderliste mit HLS-Adresse) gehen nur noch mit der besten Variante bis 1920×1080 an die Player – bisher wählten
  die Player selbst und begannen oft niedrig (HR-Livestream 640×360). Mehrere Varianten in Full HD (25/50 Bilder)
  bleiben, Tonspuren auch; UHD-Varianten bleiben außen vor. Die angezeigte Auflösung der Livestreams kommt nun aus
  der Liste des Senders (beim Abgleich). Sendungen als MP4 nutzen wie bisher die „HD“-Adresse der Filmliste von
  MediathekView; beim ZDF steht dort teils nur 720p.
- **Hochladen über die DSM-Adresse:** bis 32 MB statt 2 MB. Eigene Cover und Banner über 2 MB scheiterten dort
  (Fehler 413 von DSMs Webserver).

## 0.7.0 – 30.11.2026

- **DS video für Samsung-TV (Tizen):** Die App (getestet mit DS video 10.7.0 auf einem Smart Monitor M5) meldet sich
  an, zeigt Filme und Serien mit Plakaten und spielt ab – über die DSM-Adresse ohne Port wie die übrigen Apps.
  - Die App schreibt Methodennamen groß (`method=Query`, `Login`); DSM nimmt das an, DS Video Revival lehnte die
    Abfrage der Schnittstellen ab („Login failed … DSM version is newer than 4.2“). Methodennamen gelten jetzt ohne
    Unterscheidung von Groß- und Kleinschreibung.
  - Die App läuft als Web-App mit dem User-Agent des Fernsehers und schickt ihre Aufrufe per POST. DSMs Webserver
    reicht sie jetzt an das Paket weiter, erkannt an User-Agent („SMART-TV“/„Tizen“) zusammen mit der Herkunft
    `file://` der App; Browser auf dem Fernseher und andere Apps bleiben unberührt. Antworten an die App tragen die
    passende CORS-Freigabe (nur für `file://`).
  - Abspielen: Datei-ID als Zeichenkette (`file={"id":"19260"}`) und `stream_id` statt `id` (Player des Fernsehers)
    werden angenommen.
  - Serie öffnen: `SYNO.VideoStation.TVShow getinfo` ergänzt.
  - Plakate: Die App lädt die Bilder nacheinander und hört beim ersten fehlenden Bild ganz auf. Titel ohne Bild
    bekommen für diese App ein neutrales Platzhalterbild.
  - Ordneransicht („by folder“): Dateien tragen für diese App den Typ „file“ statt des Bibliothekstyps (die App
    zeigte sonst „No videos available“; beim Original nicht belegt). Andere Apps unverändert.
- **Fortsetzen in DS video:** Bei „Nein“ auf die Frage „Möchten Sie dort fortsetzen, wo Sie letztes Mal gestoppt
  haben?“ spielte die App trotzdem ab der gespeicherten Stelle. Der Server setzte die Startstelle selbst (aus der
  Zeit, als die iOS-App noch nicht fragte). Seit 0.6.9 steht die Position in jedem Dateiobjekt, die Apps fragen
  selbst und springen bei „Ja“ an die Stelle – der Server startet deshalb immer am Anfang.
- **Livestreams der Mediatheken ohne Wiedergabeposition:** Für Livestreams wird keine Position mehr gespeichert
  oder gemeldet (auch früher gespeicherte nicht). Die DS-video-Apps sprangen sonst beim Öffnen der Serie zur
  „zuletzt gesehenen“ Folge (Reiter „Episode“) statt in der Übersicht zu bleiben. Sendungen auf Abruf behalten ihre
  Position.
- **Cover und Banner von Hand** (Weboberfläche, Administratoren, Titel öffnen → „Cover und Banner“): eigenes Bild
  hochladen oder zurücksetzen – für Filme, Serien (auch der TV-Mediatheken), Heimvideos und TV-Aufnahmen,
  zusätzlich zum Zuordnen per IMDb/TMDb. Hochgeladene Bilder haben Vorrang vor Bildern neben der Datei und aus den
  Metadaten und gelten in allen Apps (DS video, Jellyfin, Weboberfläche). Gespeichert im Datenordner unter
  `images/custom`.
  - FFmpeg bringt sie auf das Format der Apps und wandelt sie nach JPEG (auch WebP): Cover 1000×1500 (2:3), ganz
    sichtbar, die Ränder füllt das Bild selbst unscharf (z.B. ein quadratisches Logo); Banner 1920×1080 (16:9),
    auf Breite und Höhe skaliert und mittig beschnitten (nur sehr breite oder hohe Bilder werden aufgefüllt).
  - Die DS-video-Apps bekommen für Banner eine eigene Fassung (1392×1080): Die iOS-App zeigt das Banner in einem
    Feld von etwa 1,29:1 und schnitt bei 16:9 links und rechts ab (bei Logos fehlte der Rand der Schrift). Darin
    steht das ganze Banner in voller Breite, oben und unten unscharf aufgefüllt; Apps mit 16:9-Feld schneiden nur
    diese Füllung ab.
- **Weboberfläche:**
  - Anmeldung: Haken **„Angemeldet bleiben“**. Die Sitzung übersteht dann Schließen des Browsers, Ruhezustand und
    neue Tabs, gilt 30 statt 7 Tage seit der letzten Nutzung, und das Paket hält die DSM-Sitzung wach, damit DSM
    sie nicht wegen Untätigkeit beendet (das Passwort wird nicht gespeichert). Abmelden, Trennen unter
    „Verbindungen“ und Beenden der Sitzung in DSM wirken wie bisher.
  - Mediathek auf dem Handy: Die Leiste mit Filme/Serien/…, Suche und Sortierung bleibt auch im Hochformat beim
    Scrollen oben stehen – kompakt (Bibliotheken in einer waagrecht wischbaren Zeile, darunter Suche und
    Sortierung); die Kopfzeile scrollt dort weg (sie belegte rund ein Drittel des Bildschirms). Ab 700 Pixel Breite
    bleiben beide stehen.
- **Jellyfin-App fürs iPhone:** „Anderen Server wählen“ auf der Anmeldeseite gibt es nur noch in der App für
  Android (dort öffnet er die Serverauswahl der App); auf dem iPhone verwaltet die App ihre Server unter
  „Einstellungen“.
- **Protokoll:** Abgelehnte Video-Station-Aufrufe (unbekannte API oder Methode, nicht unterstützte Version, fehlende
  Angaben) und Bildanfragen ohne Bild („vs: kein Banner für id …“) stehen mit Grund im Protokoll.

## 0.6.9 – 29.11.2026

- **TV-Mediatheken:** Neuer Reiter **TV-Mediatheken** in der Weboberfläche (Administratoren). Sendungen der
  öffentlich-rechtlichen Mediatheken (ARD, ZDF, arte, 3sat, KiKA, Phoenix, die Dritten, ORF, SRF u.a.) über
  MediathekViewWeb suchen und abonnieren. Die Folgen erscheinen als Serien in einer eigenen Bibliothek
  „TV-Mediathek“ (Name einstellbar) in den DS-video-Apps, den Jellyfin-Apps und der Mediathek der
  Weboberfläche und laufen direkt von den Servern der Sender – nichts wird heruntergeladen.
  - Abgleich alle 3 Stunden, nach dem Speichern und auf Knopfdruck; neue Folgen kommen automatisch hinzu,
    abgelaufene Sendungen verschwinden.
  - Je Abo: Name der Serie, „Titel enthält“, Mindestlänge, „Nur letzte Tage“. Qualität HD/Standard/Niedrig.
  - Staffel/Folge aus dem Titel („S12/E08“), sonst Staffel = Jahr. Fassungen mit Audiodeskription/Gebärdensprache
    ausgeblendet (abschaltbar), Doppelte (mehrere Sender, Wiederholung) nur einmal.
  - Wer sie sieht: **Benutzerrechte → TV-Mediatheken**. Die DS-video-Apps bekommen HLS (Bild unverändert),
    Jellyfin-Apps und Browser die MP4-Datei direkt (über DS Video Revival, mit Spulen); Download möglich.
  - Neueste Sendung zuerst: Folgen ohne Nummer im Titel werden je Staffel (Jahr) rückwärts gezählt – die
    neueste ist Folge 1 und rückt bei jeder neuen Sendung nach. Die DS-video-Apps sortieren selbst nach
    Folgennummer, nur so steht dort die neueste oben. Jellyfin-Apps und Weboberfläche ordnen nach Sendezeit
    (neueste oben, Staffeln ebenso); Weiterspielen läuft von alt nach neu. Folgen mit Nummer im Titel
    („S12/E08“) behalten ihre Nummer und stehen in DS video aufsteigend.
  - Bilder: Folgen bekommen das Vorschaubild ihrer Sendungsseite beim Sender (ARD-, ZDF-Mediathek u.a.), einmal
    geholt und mit FFmpeg verkleinert – auch in DS video. Plakat und Beschreibung der Serie sucht die
    Metadaten-Suche gleich nach dem Abgleich. Findet sie kein Plakat (z.B. bei neuen Doku-Reihen), bekommt die
    Serie das Bild des Senders: beim ZDF das der Serienseite, sonst das Vorschaubild der neuesten Folge – als
    Plakat im Hochformat, das breite Bild ganz sichtbar vor unscharfem Hintergrund. Ein Plakat aus den
    Metadaten hat Vorrang.
  - „Zuordnen“ und „Neu laden“ ändern bei Mediathek-Serien nur die Serie; Titel und Texte der Folgen bleiben die
    der Mediathek.
- **Livestreams der Mediatheken:** Livestreams (und Sendungen, die die Mediathek als HLS-Liste anbietet, z.B.
  Arte, ORF, SRF) laufen ohne FFmpeg: DS video, die Jellyfin-Apps und die Weboberfläche bekommen die Liste des
  Senders und spielen sie selbst – mit allen Qualitätsstufen, Untertiteln und Tonspuren des Senders. Jellyfin
  meldet Livestreams als endlos. Herunterladen und Fortsetzen gibt es bei Livestreams nicht.
  - Die Sicherheitsrichtlinie (Content-Security-Policy) der Weboberfläche und der Mediathek der Jellyfin-App
    erlaubt dafür Medien- und Datenabrufe von den Netzen der Sender (u.a. Akamai, ARD-CDN, ZDF, Arte, ORF, SRF)
    und den Rechnern der abonnierten Livestreams.
  - Die Weboberfläche nutzt dafür die vollständige Fassung von hls.js (1.5.20, unverändert aus dem npm-Paket),
    die auch eigene Tonspuren abspielt.
- **Weboberfläche:**
  - Status: „Sitzungen“ heißt jetzt „Aktive Sitzungen“ und zählt nur Verbindungen, die gerade genutzt werden (wie
    unter „Verbindungen“ aktiv bzw. Wiedergabe) – bisher alle gespeicherten Anmeldungen der letzten 7 Tage.
    „Serien / Folgen“ zählt die Serien der TV-Mediatheken nicht mit (die stehen bei „TV-Mediatheken“).
  - Anmeldung: Augen-Knopf im Passwortfeld zeigt bzw. verbirgt das eingegebene Passwort.
  - Mediathek: Die Leiste mit Filme/Serien/…, Suche und Sortierung ist grau abgesetzt und bleibt beim Scrollen unter
    der Kopfzeile stehen (ab 700 Pixel Fensterbreite; auf dem Handy scrollt sie mit, damit Platz für die Titel bleibt).
    Auf dem Handy im Hochformat brechen die Knöpfe in eine zweite Zeile um, statt abgeschnitten zu werden.
- **Wiedergabe bricht nicht mehr nach einigen Minuten ab:**
  - Ruft ein Player eine Weile nichts ab (Pause, oder er spielt aus einem großen Puffer), wurde die Umwandlung nach
    90 Sekunden samt Liste entfernt – danach brach die Wiedergabe ab. Jetzt ruht sie nur (FFmpeg beendet, Segmente
    gelöscht) und geht beim nächsten Abruf an der Stelle weiter; entfernt wird sie erst nach 6 Stunden.
  - TV-Mediatheken: Kappt der Server eines Senders die Verbindung, verbindet FFmpeg an derselben Stelle neu. Die
    Direktwiedergabe (Jellyfin, Browser, Download) setzt nach einem Abbruch mit einer Bereichsanfrage fort, ohne
    dass der Player etwas merkt.
- **Folgenbilder in DS video (iOS):** Folgen melden ihr Szenenbild (TMDb bzw. Mediathek) jetzt mit `poster_mtime`;
  ohne diese Angabe lädt die iOS-App kein Bild.
- **Fortsetzen in DS video für Android TV:** Die App fragt jetzt „Fortsetzen?“ und springt an die gespeicherte
  Stelle. Sie liest Position und gesehenen Anteil an der Datei selbst, nicht über die Abfrage der Handy-Apps;
  beides fehlte bisher in den Dateiangaben.
- **Übernahme aus Video Station:** Einstellungen → „Übernahme aus Video Station“ übernimmt die Wiedergabepositionen
  („Fortsetzen“, „Zuletzt gesehen“) aller Benutzer aus der Datenbank der früheren Video Station, sofern sie auf der
  NAS noch vorhanden ist. Ein angezeigtes Script exportiert die Datenbank einmalig über den Aufgabenplaner in eine
  Datei im Medienordner; DS Video Revival liest nur diese Datei und ändert an DSM nichts. „Prüfen“ zeigt vorab,
  wie viele Positionen zugeordnet werden (über den Dateipfad, ersatzweise über Ordner und Dateiname, bei
  verschobenen Ordnern mit Pfad-Ersetzung). Neuere Positionen in DS Video Revival bleiben erhalten, außer
  „Auch neuere Positionen … überschreiben“ ist gewählt. Sammlungen, Favoriten und eigene Metadaten werden nicht übernommen.

## 0.6.8 – 24.11.2026

- **Weboberfläche von unterwegs, auch über QuickConnect:** Sie ist jetzt zusätzlich unter der DSM-Adresse mit
  `/dsvr/` erreichbar (z.B. `https://nas:5001/dsvr/`), über DSMs eigenen Webserver wie die DS-video-Apps. Der
  Eintrag „DS Video Revival“ im DSM-Hauptmenü öffnet sie unter derselben Adresse wie DSM statt fest über Port 5180;
  über QuickConnect angemeldet klappt er damit auch von unterwegs. Die Mediathek spielt Videos dann über DSM ab.
  An- und Abmeldung der Weboberfläche laufen immer über das Paket, auf beiden Wegen. Sonst lehnte DSM normale
  Benutzer unter der DSM-Adresse mit „Keine Berechtigung“ ab, nur Administratoren kamen hinein.
  Port 5180 im Heimnetz bleibt wie bisher. Ins Anmeldeportal (Anwendungen) lässt DSM nur eigene Anwendungen.

- **Downloads in der App „Jellyfin“ für Android:** Die App fragt vor dem Laden den Dateipfad ab („Path“) und brach
  ohne ihn mit „Missing item path“ ab. Zurück blieben leere Dateien. Der Server liefert jetzt den Dateinamen,
  ohne Ordner der NAS. Die Mediathek zeigt die Übertragung mit Prozent und Restzeit, am Ende „✓ Auf dem Handy“.
  Startet die App nicht, weist sie darauf hin, dass die App voreingestellt nur im WLAN lädt.
- **Externer Player in der App „Jellyfin“ für Android (VLC, MX Player, mpv):** Ist er in den App-Einstellungen
  gewählt, startet die Mediathek jetzt ihn statt ihres eigenen Players. Er spielt die Datei direkt, auch 4K/HEVC.
  Die Adresse für den Player enthält keine Anmeldedaten. Sie gilt deshalb nur mit der Wiedergabe-Sitzung, die
  die App kurz vorher angemeldet abgefragt hat, und nur für diesen Titel. Beim Beenden trägt die Mediathek die
  Position ein (Fortsetzen) bzw. „gesehen“.
- **DS video (iPhone) stürzte nach der Anmeldung ab**, sobald über die App „Jellyfin“ Downloads vorbereitet worden
  waren: Deren Umwandlungen standen auch in der Liste der Offline-Umwandlungen von DS video, die die App direkt nach
  der Anmeldung lädt. DS video sieht jetzt nur noch eigene Umwandlungen. Neue Aufgaben tragen ihre Herkunft, ältere
  der Mediathek werden an der fehlenden Tonspur-Angabe erkannt.
- **DS video wieder wie bis 0.6.6:** Umwandlungen für die DS-video-Apps laufen wieder genau wie vor den Anpassungen
  für die Jellyfin-Apps: 6-s-Segmente, keine Drosselung von FFmpeg, nur verkleinern (keine Farbumrechnung bei HDR,
  keine SDR-Kennzeichnung), x264-Stufe wie früher. Das gilt auch für die Offline-Umwandlung von DS video (Hoch,
  Mittel, Niedrig). Seit 0.6.7 luden Filme in DS video mit Umwandlung (z.B. unterwegs „Mittel“) sehr langsam.
  Die Änderungen für Jellyfin gelten nur noch dort. Bei 4K-HDR rechnet auch Jellyfin die Farben nicht mehr um
  (zu langsam für die CPU der NAS).
- **DS video auf dem iPhone: HEVC/4K ohne Umwandlung.** Für HEVC-Filme fordert die App eine Umwandlung an, die die
  NAS bei 4K in Software kaum in Echtzeit schafft. In Originalqualität (ohne Qualitätsprofil, also im Heimnetz)
  übernimmt der Server das HEVC-Video jetzt unverändert, auch 4K/HDR, wie die Jellyfin-Schnittstelle. Davor steht
  eine Übersichtsliste mit CODECS, Auflösung und VIDEO-RANGE, ohne die der Apple-Player HEVC nicht spielt. Nur der
  Ton wird bei Bedarf umgewandelt. Mit Qualitätsprofil (unterwegs bzw. über die externe Adresse, z.B. „Mittel“)
  wird umgewandelt, 4K unverändert bräuchte 20–40 Mbit/s.
- **DS video: 4K schneller umwandeln.** Bei 4K-Quellen braucht das Dekodieren fast die ganze CPU der NAS. Die
  übrige Arbeit sinkt jetzt um rund ein Viertel: kein Entblockungsfilter beim Dekodieren (fällt beim Verkleinern
  nicht auf), schnelleres Verkleinern, x264 „ultrafast“. Dazu 3-s-Segmente statt 6 s, damit Start und Spulen
  früher beginnen. Gemessen mit 4K HEVC 10 Bit: von 0,85- auf 1,1-fache Echtzeit auf 2 Kernen. Für Quellen bis
  1440p bleibt alles wie in 0.6.6.
- **Keine doppelten Umwandlungen mehr:** Öffnet eine Sitzung eine neue Wiedergabe, ohne die vorige zu schließen
  (z.B. App beendet), endet deren Umwandlung sofort statt erst nach 90 s Ruhe. Ebenso enden die Umwandlungen einer
  Sitzung, die durch eine Neuanmeldung desselben Geräts ersetzt wird. Vorher teilten sich beide die CPU, bei 4K lud
  dann keine von beiden.
- **Verbindungen:** Meldet sich eine App auf demselben Gerät neu an (z.B. nach einem Neustart der App), ersetzt die
  neue Sitzung die alte. Das Gerät steht nur noch einmal in der Liste und nimmt sich bei „Nur eine Verbindung“ nicht
  selbst den Platz weg. Sitzungen mit laufender Wiedergabe oder laufendem Download bleiben unberührt.
- **Externer Player und 4K/HEVC 10 Bit:** VLC zeigte auf älteren Handys bei 4K-Filmen ein stehendes Bild mit
  laufendem Ton, weil es das Original nicht schnell genug entschlüsseln konnte. Wie bei der App „DS video“ wandelt
  der Server solche Filme (über 1080p oder HEVC mit 10 Bit/HDR) jetzt für den externen Player in H.264 (höchstens
  1080p) um. Die App gibt dem Player immer die Adresse der Originaldatei, der Server leitet sie auf die Umwandlung um.
- **Paket-Zentrum:** Der Hersteller „DS Video Revival Project“ verlinkt auf das GitHub-Repo. FFmpeg 7
  (SynoCommunity) ist als Abhängigkeit eingetragen und wird bei der Installation mit angeboten, wenn es fehlt.
- **Menü in der App „Jellyfin“ für Android:** Oben rechts steht dort „Menü“ statt „Abmelden“, mit Downloads
  (Ansicht der App mit Plakaten und Offline-Wiedergabe), App-Einstellungen (z.B. Player, Downloads nur im WLAN),
  Anderen Server wählen und Abmelden. Die Android-App hat keine eigene Leiste wie die App fürs iPhone, bei
  Jellyfin öffnet diese Teile das Benutzermenü der Weboberfläche. iPhone und Browser behalten „Abmelden“.

## 0.6.7 – 21.11.2026

**Schwerpunkt: App „Jellyfin“ auf iPhone und Android** – 4K/HEVC, Downloads, Android-Anbindung, weniger Last auf der NAS.

- **4K/HEVC in der App „Jellyfin“ auf dem iPhone startet sofort.** Die Mediathek lädt jetzt wie Jellyfin die
  Übersichtsliste (`master.m3u8`). Sie enthält CODECS (aus der tatsächlichen Ausgabe von FFmpeg gelesen),
  Auflösung, Bildrate und HDR-Art (`VIDEO-RANGE=PQ/HLG/SDR`). Bisher wurde die Segmentliste direkt geladen. Dann
  fragt der Apple-Player auf dem iPhone fMP4-Segmente hunderte Male ab und startet erst nach langer Zeit oder gar
  nicht. Am Mac tritt das nicht auf. Ohne HDR-Angabe meldet er bei HDR-Filmen „Media failed to decode“. Im Test
  mit iOS 18 startete 4K-HEVC mit 50 Mbit/s nach ca. 4 s, ein Sprung dauerte ca. 1,5 s.
- **App „Jellyfin“ für Android verbindet sich.** Bisher kam nach dem Laden „Es konnte keine Verbindung hergestellt
  werden“. Die Android-App erkennt die geladene Seite an einem Skript namens `main.*.bundle.js`, wie bei der
  Jellyfin-Weboberfläche, und bricht sonst nach 10 s ab. Das Skript der Mediathek heißt jetzt
  `main.dsvr.bundle.js`. Außerdem:
  - Die Zurück-Taste geht in der Mediathek zurück und schließt auf der Startseite die App.
  - Herunterladen übernimmt die App selbst, mit „Downloads öffnen“. Dafür meldet die Mediathek der App die
    Anmeldung, wie die Jellyfin-Weboberfläche.
  - **Wiedergabe mit dem Player der App** (ExoPlayer, in der App voreingestellt): Er spielt MKV, HEVC und 4K direkt
    aus der Datei und spult darin, wie die DS-video-Apps. Bisher spielte der Player der Webseite. Der musste HLS
    über JavaScript abspielen und ruckelte vor allem bei 4K. Ist in der App der Web-Player eingestellt, spielt
    weiter die Mediathek selbst.
- **Downloads in der App „Jellyfin“ (iPhone) wieder abspielbar.** Mit „experimentellen Downloads“ fragt die App den
  Server vor dem Laden selbst nach der Datei. Bisher bekam sie dabei eine HLS-Adresse und speicherte die
  Wiedergabeliste statt des Films. Beim Abspielen kam dann „This media may be damaged“ (-11829). Jetzt bekommt sie
  die fürs iPhone vorbereitete MP4 als eigene Quelle. Ohne Vorbereitung bietet der Server keine Umwandlung mehr an,
  und die App lädt die Adresse der Mediathek.
- **Herunterladen von unterwegs (Adresse über DSM, `…/jellyfin`):** Für eine direkt ladbare Datei baut die App
  die Adresse selbst ab der Wurzel des Servers und verliert dabei `/jellyfin`. Der Abruf landete bei DSM, die App
  speicherte dessen Fehlerseite (wenige KB) als Video, und die Mediathek meldete „Download nicht gestartet“. Über
  einen Basis-Pfad bekommt die App die Datei jetzt mit vollständiger Adresse. Das Laden zählt nicht als Wiedergabe
  und ändert die Position nicht.
- **Vorbereitung fürs iPhone in Originalqualität:** H.264 und HEVC (auch 4K/HDR, als „hvc1“) werden nur
  umverpackt, AAC, AC-3 und E-AC-3 bleiben. Nur was der Apple-Player nicht kann, wird umgewandelt. Das ist
  meist eine Sache von Sekunden.
- **Fortschritt beim Herunterladen:**
  - Die Vorbereitung zeigt eine Restzeit, die jede Sekunde herunterläuft und sich am tatsächlichen
    Fortschritt ausrichtet.
  - Danach zeigt die Übertragung aufs Handy Prozent und Restzeit. Der Server zählt dafür die gesendeten Bytes.
  - Am Ende steht „✓ Auf dem iPhone – unter „Downloads“ abspielbar“.
- **Keine Markierung „heruntergeladen“:** Löscht man einen Download in der App, erfährt die Mediathek das nicht.
  Eine Markierung wäre dann falsch. Der Abschluss der Übertragung wird nur einmal gemeldet.
- **Anmeldeseite der App „Jellyfin“: „Anderen Server wählen“.** Unter Android öffnet der Knopf die Serverauswahl
  der App. Auf dem iPhone bietet die App dafür keinen Aufruf, der Knopf weist auf ihren Reiter „Einstellungen“ hin.
- **Mediathek der App „Jellyfin“: Bibliotheken laden beim Scrollen weiter.** Kommt das Ende der Liste in Sicht,
  folgen die nächsten Titel von selbst. Der Knopf „Mehr laden“ entfällt.
- **Eigener Player als Rückfall:** Startet der Apple-Player nicht innerhalb von 25 s, versucht die Mediathek
  denselben Stream mit hls.js über Managed Media Source (iOS ab 17.1), erst danach die Umwandlung.
- **Weniger Last auf der NAS:** FFmpeg läuft der Wiedergabe nur noch voraus, beim Umverpacken höchstens 2 Minuten,
  beim Umwandeln 1 Minute. Danach wird es angehalten, bis der Player aufholt. Bisher wurde der ganze Film vorab
  umverpackt, bei 4K viele Gigabyte. Segmente, die mehr als 2 Minuten zurückliegen, werden gelöscht. Das machte
  die Wiedergabe im eigenen WLAN langsamer als unterwegs und bremste die NAS, auch die Anmeldung.
- Wiedergabe startet bis zu 1,5 s schneller: Der Server wartet nicht mehr pauschal auf FFmpeg.
- **Anmeldung an der Weboberfläche schneller:** Der Sitzungsname, den DSM für ein Konto akzeptiert, wird gemerkt,
  auch über einen Neustart. Das spart einen abgelehnten DSM-Anmeldeversuch. Für Administratoren entfällt die
  Wartezeit bei der Rechteprüfung. Das Protokoll nennt die Dauer der Anmeldung.
- **Mediathek in der App „Jellyfin“ (iPhone):**
  - Filme mit H.264 kommen als **MPEG-TS-Segmente**, so wie Jellyfin selbst sie an diese App liefert. Mit fMP4 lud
    der Apple-Player bei manchen Filmen (z.B. Blu-ray-Kopien mit DTS-Ton) das erste Segment endlos. HEVC kommt als
    fMP4, weil Apple HEVC nur so abspielt.
  - **Herunterladen:** Filme haben in der Detailansicht den Knopf **„⤓ Herunterladen“**, Folgen ein **⤓** (nur mit
    dem Recht „Herunterladen“). Die Datei landet im Reiter „Downloads“ der App. Weil der Player der App kein MKV
    kann, wandelt der Server solche Dateien vorher in MP4 um (wenn möglich nur kopiert).
  - **Unterwegs:** Vor dem Abspielen wird die Leitung zum Server gemessen (`/Playback/BitrateTest`, wie Jellyfin).
    Ist sie langsamer als die Datei, wandelt der Server mit passender Bitrate um.
  - Lädt ein Film länger als 10 s, zeigt der Player die Abrufe beim Server und das Format der Datei.
- **HDR-Filme umwandeln** (HDR10/PQ, HLG): Tonemapping auf SDR (BT.709) mit `zscale`/`tonemap`, sonst
  umgerechnete Farbmatrix. Bisher übernahm FFmpeg die HDR-Kennzeichnung, und der iPhone-Player startete nicht.
- **Spulen beim Umwandeln** schneller: 3-s-Segmente statt 6 s; bei 4K-Quellen kodiert libx264 mit „superfast“.
- **Weboberfläche:** Das Feld „Bestätigungscode (2FA)“ ist auf der Anmeldeseite wieder immer sichtbar. Für die
  Jellyfin-Apps bleibt es bei Konto und Passwort bzw. Quick Connect.
- Jellyfin-Schnittstelle: Nennt eine App „ts“ als Container für HLS, liefert der Server MPEG-TS
  (`SegmentContainer=ts`). `MaxStreamingBitrate` begrenzt auch die Videobitrate der Umwandlung.

## 0.6.6 – 19.11.2026

**Neu: Jellyfin-Apps** (Einstellungen → Jellyfin-Schnittstelle, standardmäßig aus, siehe [docs/jellyfin.md](docs/jellyfin.md))

- Jellyfin-Apps wie Infuse, Swiftfin, Jellyfin für Android TV, Findroid und Streamyfin nutzen dieselbe Mediathek:
  Bibliotheken, Serien/Staffeln/Folgen, Plakate, Suche, „Fortsetzen“, „Als Nächstes“, „Zuletzt hinzugefügt“,
  Favoriten, gesehen/ungesehen. Wiedergabe direkt oder per HLS-Umwandlung, Untertitel. Es gelten dieselben
  Benutzerrechte und Wiedergabepositionen wie in den DS-video-Apps.
- Anmeldung mit DSM-Konto oder Quick Connect (auch für Konten mit Zwei-Faktor-Anmeldung).
- Eigener Port (Standard 8096), zusätzlich über DSM unter `/jellyfin`, automatische Suche im Heimnetz.
- Neuer Reiter „Jellyfin-Apps“ mit Adressen, Quick Connect und angemeldeten Geräten. Jellyfin-Apps erscheinen unter
  „Verbindungen“ und lassen sich trennen.
- **Offizielle App „Jellyfin“ (iPhone/Android):** Sie zeigt nur die Weboberfläche des Servers an, dafür liefert
  DS Video Revival unter `/web/` eine eigene, einfache Mediathek: Startseite mit „Weiterschauen“, „Als Nächstes“ und
  neuen Titeln je Bibliothek, Bibliotheken mit Sortierung, Suche, Detailansicht mit Staffeln, Folgen und Zurück-Knopf,
  Wiedergabe direkt oder umgewandelt mit Untertiteln, Fortsetzen. Anmeldung mit Passwort oder Quick Connect,
  Deutsch/Englisch nach Gerätesprache. Startet ein Film nicht, wird er automatisch stärker umgewandelt.
- Bedingungen aus dem Geräteprofil der Apps (z.B. „H.264 höchstens 8 Bit“) werden beachtet. Die gewählte Tonspur
  entscheidet, ob der Ton kopiert oder umgewandelt wird.

**Weboberfläche**

- Deutsch oder Englisch: Auswahl oben rechts (Automatisch nach Browser/System, Deutsch, English), auch auf der
  Anmeldeseite.
- Der Port der Weboberfläche ist in den Einstellungen änderbar (mit Prüfung auf reservierte und belegte Ports), dazu
  gibt es **„DS Video Revival neu starten“**. Nach einem Portwechsel wechselt die Oberfläche selbst zum neuen Port.
- „Sprache“ der Metadaten heißt jetzt „Sprache der Inhalte (Metadaten)“.

**Wiedergabe (auch in den DS-video-Apps)**

- H.264 mit 10 Bit („High 10“) bzw. 4:2:2/4:4:4 wird nach H.264 8 Bit umgewandelt. Diese Videos können iPhone,
  iPad, Apple TV, Android und Browser nicht abspielen.
- Dolby Vision Profil 7 (UHD-Blu-ray mit Erweiterungsschicht): Die Dolby-Vision-Angabe wird beim Umverpacken
  entfernt, Apple-Geräte spielen dann die HDR10-Basis ab.
- Eine leere `sdtp`-Box, die manche FFmpeg-Versionen schreiben, wird aus umverpackten Videos entfernt. Mit ihr
  spielen Apple-Geräte HEVC-Videos nicht ab.
- Protokoll: Die Wiedergabe-Abrufe der Jellyfin-Schnittstelle stehen für die Fehlersuche im Protokoll
  (`jellyfin-zugriff:`).

## 0.5.42 – 17.11.2026 · erste Veröffentlichung

Erste öffentliche Version auf GitHub. Pakete für x86_64, aarch64 und armv7 (DSM 7.2 oder neuer).

- DS-video-Apps (iOS/iPadOS, Android, Android TV): Filme, Serien, Heimvideos, TV-Aufnahmen, Ansicht „Nach Ordner“,
  „Zuletzt gesehen“, Fortsetzen, Offline-Download und -Umwandlung; Verbindung über die DSM-Adresse ohne Port oder QuickConnect.
- Weboberfläche: Mediathek mit Wiedergabe; Metadaten (Wikidata, Wikipedia, TVmaze, IMDb, optional TMDb) mit Korrektur per IMDb-ID.
- Benutzerrechte: Freigaben, Altersgrenzen, Herunterladen, „Nur eine Verbindung gleichzeitig“ mit Ruhezeit.
- Verbindungen: aktive Geräte anzeigen, trennen und zeitweise sperren.
- Ordneransicht (DSM-Administratoren): Dateipfade, Doppelgänger-Suche mit „Ignorieren“, Löschen, File Station.
- DSM-Updates ohne Neuinstallation des Pakets.
- Anmelden und Abmelden in der Weboberfläche lassen die DSM-Sitzung im selben Browser unberührt.

---

## Entwicklung vor der Veröffentlichung

### 0.5.41
- Weboberfläche: Abmelden meldete auch von DSM ab, weil die Anmeldung das DSM-Sitzungs-Cookie im Browser ersetzte (behoben in 0.5.42).

### 0.5.40
- Ordneransicht, „Nur Doppelgänger“: einzelne Dateien ignorieren (dauerhaft), Liste „Ignorierte Dateien“ mit „Wieder anzeigen“.
- Weboberfläche: Anmelde-Knopf während der Anmeldung gesperrt (keine doppelten Sitzungen).

### 0.5.38 – 16.11.2026
- Apps: „Zuletzt gesehen“ zeigt nur Titel, die das angemeldete Konto angesehen hat, zuletzt gesehene zuerst (Filme, Heimvideos, TV-Aufnahmen, Serien).
- Apps: „Zuletzt hinzugefügt“ bei Serien sortiert nach der neuesten Folge.
- „Nur eine Verbindung gleichzeitig“: Ruhezeit einstellbar (1–240 Minuten, Standard 5).
- Verbindungen: Trennen mit optionaler Gerätesperre (15 Minuten bis 24 Stunden), Liste „Gesperrte Geräte“ mit „Sperre aufheben“.

### 0.5.37 – 16.11.2026
- Serien in der Weboberfläche: vollständige Folgenbeschreibung, Auflösung und Dateigröße je Folge.

### 0.5.36 – 16.11.2026
- Plakate werden auf Gültigkeit geprüft: Fehlende, leere oder kaputte lokale Plakate fallen auf das Plakat aus den Metadaten zurück; liefert TMDb kein Plakat, wird eines aus der Bilderliste genommen.

### 0.5.35 – 16.11.2026
- Manuelle Zuordnung per IMDb-ID mit TMDb-Schlüssel über TMDb (Plakat, Hintergrund, deutsche Texte); ohne Schlüssel Plakat-Rückfall über Wikimedia Commons.
- Zuordnung funktioniert auch für Serien.

### 0.5.34 – 16.11.2026
- Doppelgänger: DVD-Ordner (VIDEO_TS/VOB) verschiedener Discs und Teile wie „1von3“ gelten nicht als Doppelgänger; Folgen ohne erkannte Nummer werden nicht verglichen.
- Detailansicht: IMDb-Feld startet leer; Fenster schließt nicht mehr beim Markieren von Text.

### 0.5.33 – 16.11.2026
- Benutzerrechte: „Nur eine Verbindung gleichzeitig“ für ausgewählte Benutzer/Gruppen.
- Neuer Reiter „Verbindungen“: aktive Geräte (Gerät, Adresse, Zustand, Titel) anzeigen und trennen.

### 0.5.30 – 0.5.32
- Ordneransicht: Filter nach Medienart, Ansicht „Nur Doppelgänger“, Löschen einzelner Dateien und „Alle Doppelgänger löschen“ (beste Datei bleibt); Löschen über DSM, wenn das Paket keine Schreibrechte hat; mehrteilige Filme (CD1/CD2, Teil 1/2 …) sind keine Doppelgänger.
- Detailansicht: Auflösung und Dateigröße unter der Beschreibung; Logo in der Kopfzeile.

### 0.5.24 – 0.5.29
- Ordneransicht mit Dateipfaden (nur DSM-Administratoren), Info-Knopf an den Kacheln, Sprung in die File Station.
- Apps: Ansicht „Nach Ordner“ zeigt alle Medien eines Ordners ohne Durchklicken; Ordnerkacheln mit Plakat-Vorschau.
- DSMs Webserver für lange Wiedergaben eingestellt (Abbrüche nach einigen Minuten behoben).

### 0.5.21 – 0.5.23
- Offline-Download und Offline-Umwandlung in den Apps (hoch/mittel/niedrig).
- Benutzerrechte: wer herunterladen darf.

### 0.5.15 – 0.5.19
- Titel umbenennen und löschen (Administratoren), Bibliotheken und TV-Aufnahmen, eigene Gruppen und Administratoren.

### 0.5.0
- Benutzerrechte: Freigaben je Medienordner und Altersgrenzen (FSK).

### 0.4.x
- Verbindung ohne Portangabe wie früher Video Station: DSMs eigener Webserver reicht die Aufrufe der DS-video-Apps an das Paket weiter; DSM bleibt auf 5000/5001.
- Fortsetzen der Wiedergabe auch bei Apps, die die Position nicht abfragen (ab 0.4.10).

### 0.3.x
- Datenmodelle der Apps vollständig umgesetzt (behebt Absturz beim Antippen).
- Wiedergabe mit Synologys FFmpeg ohne AAC-Encoder (Remux), Analyse ohne ffprobe; Upload- und Update-Probleme im früheren Port-Modus behoben.

### 0.2.0
- Wiedergabe: Direct Play, HLS-Remux, Umwandlung nach H.264 (VAAPI, falls vorhanden); Mediathek im Browser; Metadaten ohne Schlüssel.

### 0.1.x
- Erster Feldtest mit DS video (iPhone): Anmeldung über DSM und Filmliste.
