package mediathek

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
	"dsvideorevival/internal/stream"
)

// Laufendes Programm der Livesender (Senderlisten, Livestreams der
// TV-Mediathek): öffentlich-rechtliche Sender über die Programmdaten von ARD
// und ZDF (wie die App „Zapp“ von MediathekView, github.com/mediathekview/
// zapp-backend), übrige Sender einer Senderliste vom Receiver (OpenWebif,
// /api/epgservicenow und /api/epgservicenext; PCTV Broadway, siehe pctvNow). Gilt nur für die
// Beschreibung – als Bild zeigen alle Livesender ihr Senderlogo (Livestreams
// der TV-Mediathek: siehe liveLogos), nicht das der laufenden Sendung. Besteht
// eine Serie nur aus einem Livestream (Abo „Arte“), zeigt auch die Serie die
// Sendung.

// Adressen der Programmdaten (Variablen für Tests).
var (
	ardNowNextURL = "https://programm-api.ard.de/nownext/api/channel?channel="
	zdfLiveURL    = "https://www.zdf.de/live-tv"
	zdfEPGURL     = "https://api.zdf.de/cmdm/epg/broadcasts"
)

const (
	epgEvery  = time.Minute      // Prüfung, ob eine Sendung zu Ende ist
	epgRetry  = 10 * time.Minute // nach einem Fehler
	epgNoData = 5 * time.Minute  // ohne laufende Sendung in den Daten
)

// ardChannels: Kennungen der ARD-Programmdaten (zapp-backend).
var ardChannels = map[string]string{
	"das_erste":          "Y3JpZDovL2Rhc2Vyc3RlLmRlL2xpdmUvY2xpcC9hYmNhMDdhMy0zNDc2LTQ4NTEtYjE2Mi1mZGU4ZjY0NmQ0YzQ",
	"tagesschau24":       "Y3JpZDovL2Rhc2Vyc3RlLmRlL3RhZ2Vzc2NoYXUvbGl2ZXN0cmVhbQ",
	"br_sued":            "Y3JpZDovL2JyLmRlL0xpdmVzdHJlYW0tQlItU8O8ZA",
	"br_nord":            "Y3JpZDovL2JyLmRlL0xpdmVzdHJlYW0tQlItTm9yZA",
	"hr":                 "Y3JpZDovL2hyLmRlL0xpdmVzdHJlYW0tSFI",
	"mdr_thueringen":     "Y3JpZDovL21kci5kZS9MaXZlc3RyZWFtLU1EUi1UaMO8cmluZ2Vu",
	"mdr_sachsen":        "Y3JpZDovL21kci5kZS9MaXZlc3RyZWFtLU1EUi1TYWNoc2Vu",
	"mdr_sachsen_anhalt": "Y3JpZDovL21kci5kZS9MaXZlc3RyZWFtLU1EUi1TYWNoc2VuLUFuaGFsdA",
	"ndr_sh":             "Y3JpZDovL25kci5kZS9MaXZlc3RyZWFtLU5EUi1TY2hsZXN3aWctSG9sc3RlaW4",
	"ndr_nds":            "Y3JpZDovL25kci5kZS9MaXZlc3RyZWFtLU5EUi1OaWVkZXJzYWNoc2Vu",
	"ndr_mv":             "Y3JpZDovL25kci5kZS9MaXZlc3RyZWFtLU5EUi1NZWNrbGVuYnVyZy1Wb3Jwb21tZXJu",
	"ndr_hh":             "Y3JpZDovL25kci5kZS9MaXZlc3RyZWFtLU5EUi1IYW1idXJn",
	"rb":                 "Y3JpZDovL3JhZGlvYnJlbWVuLmRlL3JhZGlvX2JyZW1lbl9saXZlc3RyZWFt",
	"rbb_berlin":         "Y3JpZDovL3JiYi1vbmxpbmUuZGUvcmJiZmVybnNlaGVuL2xpdmVfYmVybGluL3NlbmRlcGxhdHotLS1saXZlc3RyZWFtLS0tYmVybGluLS0taGxzMQ",
	"rbb_brandenburg":    "Y3JpZDovL3JiYi1vbmxpbmUuZGUvcmJiZmVybnNlaGVuL2xpdmVfYnJhbmRlbmJ1cmcvc2VuZGVwbGF0ei0tLWxpdmVzdHJlYW0tLS1icmFuZGVuYnVyZy0tLWhsczE",
	"sr":                 "Y3JpZDovL3NyLW9ubGluZS5kZS8yODQ4NjAvbGl2ZXN0cmVhbQ",
	"swr_bw":             "Y3JpZDovL3N3ci5kZS8xMzQ4MTA0Mg",
	"swr_rp":             "Y3JpZDovL3N3ci5kZS8xMzQ4MTIzMA",
	"wdr":                "Y3JpZDovL3dkci5kZS9CZWl0cmFnLTNkYTY2NGRlLTE4YzItNDY1MC1hNGZmLTRmNjQxNDcyMDcyYg",
	"one":                "Y3JpZDovL3dkci5kZS9CZWl0cmFnLTFlNjA0YWFlLTViODctNGMzNC04ZDhmLTg4OWI1ZjE2ZDU3Mw",
	"ard_alpha":          "Y3JpZDovL2JyLmRlL0xpdmVzdHJlYW0tQVJELUFscGhh",
	"arte":               "Y3JpZDovL2FydGUuZGUvTGl2ZXN0cmVhbS1BUlRF",
}

// epgNames: Name des Senders (zusammengeschrieben, siehe epgName) → Quelle.
var epgNames = map[string]string{
	"daserste": "ard:das_erste", "ard": "ard:das_erste", "erste": "ard:das_erste",
	"tagesschau24": "ard:tagesschau24", "tagesschau": "ard:tagesschau24", "ardtagesschau": "ard:tagesschau24",
	"ardtagesschau24": "ard:tagesschau24", "one": "ard:one", "ardone": "ard:one",
	"ardalpha": "ard:ard_alpha", "alpha": "ard:ard_alpha", "arte": "ard:arte", "artede": "ard:arte",
	"hr": "ard:hr", "wdr": "ard:wdr", "sr": "ard:sr", "radiobremen": "ard:rb", "rb": "ard:rb",
	"swr": "ard:swr_bw", "swrbw": "ard:swr_bw", "swrbadenwuerttemberg": "ard:swr_bw",
	"swrrp": "ard:swr_rp", "swrrheinlandpfalz": "ard:swr_rp",
	"br": "ard:br_sued", "brsued": "ard:br_sued", "bayerisches": "ard:br_sued", "brnord": "ard:br_nord",
	"mdr": "ard:mdr_sachsen", "mdrsachsen": "ard:mdr_sachsen", "mdrsachsenanhalt": "ard:mdr_sachsen_anhalt",
	"mdrthueringen": "ard:mdr_thueringen",
	"ndr":           "ard:ndr_nds", "ndrnds": "ard:ndr_nds", "ndrniedersachsen": "ard:ndr_nds", "ndrhh": "ard:ndr_hh",
	"ndrhamburg": "ard:ndr_hh", "ndrsh": "ard:ndr_sh", "ndrschleswigholstein": "ard:ndr_sh", "ndrmv": "ard:ndr_mv",
	"ndrmecklenburgvorpommern": "ard:ndr_mv",
	"rbb":                      "ard:rbb_berlin", "rbbberlin": "ard:rbb_berlin", "rbbbrandenburg": "ard:rbb_brandenburg",
	"zdf": "zdf:zdf", "3sat": "zdf:3sat", "dreisat": "zdf:3sat", "kika": "zdf:ki.ka", "phoenix": "zdf:phoenix",
	"zdfinfo": "zdf:zdfinfo", "zdfneo": "zdf:ZDFneo", "neo": "zdf:ZDFneo",
	// ältere Namen in Senderlisten von Receivern
	"einsfestival": "ard:one", "mdrsanhalt": "ard:mdr_sachsen_anhalt",
}

// epgDrop: Wörter ohne Bedeutung für die Zuordnung.
var epgDrop = map[string]bool{"livestream": true, "live": true, "stream": true, "fernsehen": true, "fs": true, "programm": true, "tv": true, "de": true}

// epgName: „HR-Fernsehen HD“ → „hr“, „Das Erste Livestream“ → „daserste“.
func epgName(s string) string {
	var ts []string
	for _, t := range logoTokens(s) {
		if !epgDrop[t] {
			ts = append(ts, t)
		}
	}
	return strings.Join(ts, "")
}

// epgPublic: Quelle für einen öffentlich-rechtlichen Sender („ard:…“,
// „zdf:…“) nach Name, sonst nach dem Sender laut Mediathek.
func epgPublic(title, channel string) string {
	for _, n := range []string{epgName(title), epgName(channel)} {
		if n == "" {
			continue
		}
		if s, ok := epgNames[n]; ok {
			return s
		}
		// Regionalprogramme mit Ortsnamen: „WDR Köln“ → WDR
		for _, p := range []string{"wdr", "swr", "ndr", "mdr", "rbb"} {
			if strings.HasPrefix(n, p) && len(n) > len(p) {
				return epgNames[p]
			}
		}
	}
	return ""
}

// epgReceiver: Adresse von OpenWebif und Dienstreferenz für einen
// Receiver-Strom („http://box:8001/1:0:19:…:“).
func epgReceiver(streamURL, receiver string) (base, ref string) {
	u, err := url.Parse(streamURL)
	if err != nil || u.Host == "" {
		return "", ""
	}
	m := e2RefRe.FindStringSubmatch(u.Path)
	if m == nil {
		return "", ""
	}
	if receiver != "" {
		return strings.TrimRight(receiver, "/"), m[1]
	}
	b := url.URL{Scheme: u.Scheme, Host: u.Hostname(), User: u.User}
	if strings.Contains(b.Host, ":") {
		b.Host = "[" + b.Host + "]"
	}
	return b.String(), m[1]
}

type epgResult struct {
	now  library.LiveNow
	err  error
	code int // HTTP-Status bei Fehlern (Receiver: Anmeldung)
}

// epgLoop lädt das Programm, sobald eine Sendung zu Ende ist.
func (m *Manager) epgLoop(ctx context.Context) {
	t := time.NewTicker(epgEvery)
	defer t.Stop()
	for {
		m.epgRound(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (m *Manager) epgRound(ctx context.Context) {
	cfg := m.Cfg()
	if !cfg.Mediathek.Enabled {
		return
	}
	abos := map[string]config.MediathekAbo{}
	for _, a := range cfg.Mediathek.Abos {
		abos[a.ID] = a
	}
	now := time.Now()
	m.epgMu.Lock()
	if m.epgNext == nil {
		m.epgNext, m.epgErr, m.epgDead = map[int]time.Time{}, map[string]string{}, map[string]time.Time{}
	}
	m.epgMu.Unlock()
	cache := map[string]epgResult{} // je Quelle einmal je Durchlauf
	errs := map[string]string{}
	for _, t := range m.Lib.LiveTargets() {
		if ctx.Err() != nil {
			return
		}
		if n, ok := m.Lib.LiveNow(t.ItemID); ok && n.End > now.Unix()+5 {
			continue
		}
		m.epgMu.Lock()
		wait := m.epgNext[t.ItemID].After(now)
		m.epgMu.Unlock()
		if wait {
			continue
		}
		a := abos[t.Abo]
		key, host := "", ""
		if p := epgPublic(t.Title, t.Channel); p != "" {
			key = p
			host = hostOf(map[bool]string{true: ardNowNextURL, false: zdfEPGURL}[strings.HasPrefix(p, "ard:")])
		} else if t.List {
			if base, ref := epgReceiver(t.URL, receiverBase(a, t.URL)); base != "" {
				key, host = "e2:"+base+"|"+ref, base
			} else if base, id, name := epgPCTV(t.URL); base != "" {
				key, host = "pctv:"+base+"|"+id+"|"+name, base
			}
		}
		if key == "" {
			m.setEPGNext(t.ItemID, now.Add(time.Hour)) // ohne Quelle: selten erneut (Liste kann sich ändern)
			continue
		}
		m.epgMu.Lock()
		deadUntil := m.epgDead[host]
		m.epgMu.Unlock()
		if deadUntil.After(now) {
			continue
		}
		r, ok := cache[key]
		if !ok {
			r = m.epgFetch(ctx, key)
			cache[key] = r
			if r.err != nil {
				var ue *url.Error
				if errors.As(r.err, &ue) || r.code == http.StatusUnauthorized || r.code == http.StatusForbidden {
					m.epgMu.Lock()
					m.epgDead[host] = now.Add(epgRetry)
					m.epgMu.Unlock()
					log.Printf("mediathek: Programm von %s nicht erreichbar – erneut in %v: %v", stream.HideCredentials(host), epgRetry, stream.HideCredentials(r.err.Error()))
				}
			}
		}
		switch {
		case r.err != nil:
			msg := r.err.Error()
			var ue *url.Error
			src, _, _ := strings.Cut(key, ":")
			switch {
			case src == "e2" && (errors.As(r.err, &ue) || r.code != 0 && r.code != http.StatusOK):
				msg = "Receiver: " + receiverError(hostOf(host), r.code, nil, r.err).Error()
			case src == "pctv" && r.code == http.StatusUnauthorized:
				msg = "PCTV Broadway: Anmeldung abgelehnt – PIN in der Senderliste prüfen (Liste neu aus dem Gerät exportieren)"
			case src == "pctv" && (errors.As(r.err, &ue) || r.code != 0 && r.code != http.StatusOK):
				msg = "PCTV Broadway: " + receiverError(hostOf(host), r.code, nil, r.err).Error()
			case errors.As(r.err, &ue):
				msg = map[string]string{"ard": "ARD", "zdf": "ZDF"}[src] + ": " + hostOf(ue.URL) + " nicht erreichbar"
			}
			errs[t.Abo] = stream.HideCredentials(msg)
			m.setEPGNext(t.ItemID, now.Add(epgRetry))
			continue
		case r.now.Title == "":
			m.setEPGNext(t.ItemID, now.Add(epgNoData))
			continue
		}
		n := r.now
		if t.Single {
			n.Show = t.ShowID
		}
		if n.End <= now.Unix() {
			n.End = now.Add(epgNoData).Unix()
		}
		m.Lib.SetLiveNow(t.ItemID, n)
		m.setEPGNext(t.ItemID, time.Time{})
	}
	m.epgMu.Lock()
	for _, a := range cfg.Mediathek.Abos {
		if e, ok := errs[a.ID]; ok {
			m.epgErr[a.ID] = e
		} else if len(cache) > 0 {
			delete(m.epgErr, a.ID)
		}
	}
	m.epgMu.Unlock()
}

func (m *Manager) setEPGNext(item int, t time.Time) {
	m.epgMu.Lock()
	defer m.epgMu.Unlock()
	if t.IsZero() {
		delete(m.epgNext, item)
	} else {
		m.epgNext[item] = t
	}
}

// epgStatus: Sender mit laufendem Programm und letzter Fehler je Abo.
func (m *Manager) epgStatus() (map[string]int, map[string]string) {
	have := map[string]int{}
	for _, t := range m.Lib.LiveTargets() {
		if _, ok := m.Lib.LiveNow(t.ItemID); ok {
			have[t.Abo]++
		}
	}
	m.epgMu.Lock()
	defer m.epgMu.Unlock()
	errs := map[string]string{}
	for k, v := range m.epgErr {
		errs[k] = v
	}
	return have, errs
}

func (m *Manager) epgFetch(ctx context.Context, key string) epgResult {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	src, id, _ := strings.Cut(key, ":")
	switch src {
	case "ard":
		return m.ardNow(ctx, ardChannels[id])
	case "zdf":
		return m.zdfNow(ctx, id)
	case "e2":
		base, ref, _ := strings.Cut(id, "|")
		return m.receiverNow(ctx, base, ref)
	case "pctv":
		p := strings.SplitN(id, "|", 3)
		for len(p) < 3 {
			p = append(p, "")
		}
		return m.pctvNow(ctx, p[0], p[1], p[2], time.Now())
	}
	return epgResult{err: errors.New("unbekannte Quelle")}
}

// apiGet: JSON abrufen (öffentliche Adressen nur nach publicHost).
func (m *Manager) apiGet(ctx context.Context, raw string, hdr map[string]string, private bool) ([]byte, int, error) {
	return m.apiDo(ctx, http.MethodGet, raw, nil, hdr, private)
}

// apiDo wie apiGet, auch mit Methode und Inhalt (z.B. POST an GraphQL).
func (m *Manager) apiDo(ctx context.Context, method, raw string, body []byte, hdr map[string]string, private bool) ([]byte, int, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, 0, fmt.Errorf("ungültige Adresse")
	}
	client := &http.Client{Timeout: 15 * time.Second}
	if !private {
		if err := m.publicHost(ctx, u); err != nil {
			return nil, 0, err
		}
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("zu viele Weiterleitungen")
			}
			return m.publicHost(req.Context(), req.URL)
		}
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, _ := http.NewRequestWithContext(ctx, method, u.String(), rd)
	req.Header.Set("User-Agent", m.Client.UserAgent)
	req.Header.Set("Accept", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode != http.StatusOK {
		return b, resp.StatusCode, fmt.Errorf("%s: HTTP %d", u.Host, resp.StatusCode)
	}
	return b, resp.StatusCode, nil
}

// ---------- ARD ----------

// ardNow: programm-api.ard.de/nownext – „events“ mit title.short,
// title.subTitle, synopsis, startDate, endDate (wie zapp-backend).
func (m *Manager) ardNow(ctx context.Context, id string) epgResult {
	if id == "" {
		return epgResult{err: errors.New("ARD: Sender unbekannt")}
	}
	b, _, err := m.apiGet(ctx, ardNowNextURL+id, nil, false)
	if err != nil {
		return epgResult{err: fmt.Errorf("ARD: %w", err)}
	}
	return parseARD(b, time.Now())
}

func parseARD(b []byte, now time.Time) epgResult {
	var doc struct {
		Events []json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return epgResult{err: fmt.Errorf("ARD: %v", err)}
	}
	type ev struct {
		Title struct {
			Short    string `json:"short"`
			SubTitle string `json:"subTitle"`
		} `json:"title"`
		Synopsis  string    `json:"synopsis"`
		StartDate time.Time `json:"startDate"`
		EndDate   time.Time `json:"endDate"`
	}
	var evs []ev
	for _, r := range doc.Events {
		var e ev
		if json.Unmarshal(r, &e) == nil && e.Title.Short != "" && !e.StartDate.IsZero() {
			evs = append(evs, e)
		}
	}
	var res epgResult
	cur := -1
	for i, e := range evs {
		if !e.StartDate.After(now) && (e.EndDate.IsZero() || e.EndDate.After(now)) {
			cur = i
			break
		}
	}
	if cur < 0 {
		return res
	}
	e := evs[cur]
	res.now = library.LiveNow{Title: strings.TrimSpace(e.Title.Short), Subtitle: strings.TrimSpace(e.Title.SubTitle),
		Text: plainText(e.Synopsis), Start: e.StartDate.Unix(), End: e.EndDate.Unix(), Source: "ARD"}
	if e.EndDate.IsZero() {
		res.now.End = 0
	}
	next := -1
	for i, x := range evs {
		if i != cur && !x.StartDate.Before(e.EndDate) && (next < 0 || x.StartDate.Before(evs[next].StartDate)) {
			next = i
		}
	}
	if next >= 0 {
		res.now.NextTitle, res.now.NextStart = strings.TrimSpace(evs[next].Title.Short), evs[next].StartDate.Unix()
	}
	return res
}

// ---------- ZDF ----------

var zdfTokenRe = regexp.MustCompile(`videoToken[\\\s:"{]*apiToken[\\\s:"]*([\w.-]{40,})`)

// zdfNow: api.zdf.de/cmdm/epg/broadcasts – letzte bis jetzt begonnene Sendung
// (Zugang wie zapp-backend: apiToken aus zdf.de/live-tv).
func (m *Manager) zdfNow(ctx context.Context, svc string) epgResult {
	for try := 0; try < 2; try++ {
		tok, err := m.zdfToken(ctx)
		if err != nil {
			return epgResult{err: fmt.Errorf("ZDF: %w", err)}
		}
		q := url.Values{"limit": {"1"}, "page": {"1"}, "order": {"desc"}, "tvServices": {svc},
			"to": {time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)}}
		b, code, err := m.apiGet(ctx, zdfEPGURL+"?"+q.Encode(), map[string]string{"Api-Auth": "Bearer " + tok,
			"Accept": "application/vnd.de.zdf.v1.0+json", "Origin": "https://www.zdf.de"}, false)
		if code == http.StatusUnauthorized || code == http.StatusForbidden {
			m.epgMu.Lock()
			m.zdfTok = "" // abgelaufen: neu holen
			m.epgMu.Unlock()
			continue
		}
		if err != nil {
			return epgResult{err: fmt.Errorf("ZDF: %w", err)}
		}
		return parseZDF(b, time.Now())
	}
	return epgResult{err: errors.New("ZDF: Zugang abgelehnt")}
}

func (m *Manager) zdfToken(ctx context.Context) (string, error) {
	m.epgMu.Lock()
	tok := m.zdfTok
	m.epgMu.Unlock()
	if tok != "" {
		return tok, nil
	}
	b, err := m.download(ctx, zdfLiveURL, "text/html", 4<<20, false)
	if err != nil {
		return "", err
	}
	mm := zdfTokenRe.FindSubmatch(b)
	if mm == nil {
		return "", errors.New("Zugangsschlüssel nicht gefunden")
	}
	m.epgMu.Lock()
	m.zdfTok = string(mm[1])
	m.epgMu.Unlock()
	return string(mm[1]), nil
}

func parseZDF(b []byte, now time.Time) epgResult {
	var doc struct {
		Broadcasts []struct {
			Title        string    `json:"title"`
			Subtitle     string    `json:"subtitle"`
			Text         string    `json:"text"`
			AirtimeBegin time.Time `json:"airtimeBegin"`
			AirtimeEnd   time.Time `json:"airtimeEnd"`
		} `json:"http://zdf.de/rels/cmdm/broadcasts"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return epgResult{err: fmt.Errorf("ZDF: %v", err)}
	}
	var res epgResult
	if len(doc.Broadcasts) == 0 {
		return res
	}
	x := doc.Broadcasts[0]
	if x.Title == "" || x.AirtimeBegin.After(now) || !x.AirtimeEnd.IsZero() && !x.AirtimeEnd.After(now) {
		return res
	}
	res.now = library.LiveNow{Title: strings.TrimSpace(x.Title), Subtitle: strings.TrimSpace(x.Subtitle), Text: plainText(x.Text),
		Start: x.AirtimeBegin.Unix(), End: x.AirtimeEnd.Unix(), Source: "ZDF"}
	if x.AirtimeEnd.IsZero() {
		res.now.End = 0
	}
	return res
}

// ---------- Receiver (OpenWebif) ----------

// receiverNow: /api/epgservicenow?sRef=… und /api/epgservicenext – je
// „events“ mit title, shortdesc, longdesc, begin_timestamp, duration_sec
// (OpenWebif, controllers/models/services.py getNowNextEpg).
func (m *Manager) receiverNow(ctx context.Context, base, ref string) epgResult {
	q := "?sRef=" + url.QueryEscape(ref)
	b, code, err := m.apiGet(ctx, base+"/api/epgservicenow"+q, nil, true)
	if err != nil {
		return epgResult{err: fmt.Errorf("Receiver: %w", err), code: code}
	}
	res := parseReceiver(b, nil)
	if res.err != nil || res.now.Title == "" {
		return res
	}
	if nb, _, err := m.apiGet(ctx, base+"/api/epgservicenext"+q, nil, true); err == nil {
		res = parseReceiver(b, nb)
	}
	return res
}

// PCTV Broadway: Die Senderliste des Geräts nennt Sender als
// „…/basicauth/TVC/Preview?channel=i111:DDvbS2:f11493750:…“ (Anmeldung
// „User:<MD5 der PIN>“ in der Adresse). Programmdaten liefert
// /TVC/user/data/epg?ids=<Sender>&extended=1&start=…&end=… (Millisekunden)
// als [{Id, Entries:[{Title, StartTime, EndTime, ShortDescription,
// LongDescription}]}] – so fragt das Kodi-Addon pvr.pctv
// (github.com/kodi-pvr/pvr.pctv, PctvData.cpp). Die Sendernummer („Id“)
// stammt aus /TVC/user/data/tv/channels?available=1 ([{Id, DisplayName}]):
// „i111“ der Senderliste, falls es diese Nummer gibt, sonst der Sender mit
// dem Namen aus „…:nDas+Erste+HD“ bzw. dem Namen in der Liste.
var pctvChanRe = regexp.MustCompile(`^i?(\d+)(?::|$)`)

// epgPCTV: Basisadresse (mit Anmeldung), Sendernummer laut Senderliste und
// Sendername eines Broadway-Senders.
func epgPCTV(streamURL string) (base, id, name string) {
	u, err := url.Parse(streamURL)
	if err != nil || u.Host == "" {
		return "", "", ""
	}
	i := strings.Index(u.Path, "/TVC/Preview")
	if i < 0 {
		return "", "", ""
	}
	// nicht u.Query(): der Wert enthält „;“ (Tonspuren), das Go als Trenner ablehnt
	for _, kv := range strings.Split(u.RawQuery, "&") {
		v, ok := strings.CutPrefix(kv, "channel=")
		if !ok {
			continue
		}
		m := pctvChanRe.FindStringSubmatch(v)
		if m == nil {
			continue
		}
		for _, part := range strings.Split(v, ":") {
			if n, ok := strings.CutPrefix(part, "n"); ok && n != "" {
				if d, err := url.QueryUnescape(n); err == nil {
					name = d
				}
			}
		}
		b := url.URL{Scheme: u.Scheme, Host: u.Host, User: u.User, Path: u.Path[:i]}
		return b.String(), m[1], name
	}
	return "", "", ""
}

// pctvChanList: Sender eines Broadway (Nummer → Name), je Durchlauf aktuell.
type pctvChanList struct {
	at    time.Time
	names map[int]string
}

// pctvChannels: Senderliste des Broadway (zwischengespeichert, 6 Stunden).
func (m *Manager) pctvChannels(ctx context.Context, base string) (map[int]string, error) {
	m.epgMu.Lock()
	c, ok := m.pctvChans[base]
	m.epgMu.Unlock()
	if ok && time.Since(c.at) < 6*time.Hour {
		return c.names, nil
	}
	b, code, err := m.apiGet(ctx, base+"/TVC/user/data/tv/channels?available=1", nil, true)
	if err != nil {
		return nil, epgCodeErr{err, code}
	}
	var list []struct {
		ID          int    `json:"Id"`
		DisplayName string `json:"DisplayName"`
		Name        string `json:"Name"`
	}
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("Senderliste des Broadway unlesbar: %v", err)
	}
	names := map[int]string{}
	for _, ch := range list {
		n := ch.DisplayName
		if n == "" {
			n = ch.Name
		}
		names[ch.ID] = n
	}
	m.epgMu.Lock()
	if m.pctvChans == nil {
		m.pctvChans = map[string]pctvChanList{}
	}
	m.pctvChans[base] = pctvChanList{at: time.Now(), names: names}
	m.epgMu.Unlock()
	return names, nil
}

// epgCodeErr: Fehler mit HTTP-Status (Anmeldung).
type epgCodeErr struct {
	err  error
	code int
}

func (e epgCodeErr) Error() string { return e.err.Error() }
func (e epgCodeErr) Unwrap() error { return e.err }

// pctvResolve: Sendernummer des Broadway zu Nummer bzw. Name aus der Liste.
// Der Name entscheidet: Die Nummer aus der Adresse gilt nur, wenn der Sender
// dort so heißt (sonst Programm eines fremden Senders) oder kein Name bekannt
// ist.
func pctvResolve(names map[int]string, id, name, title string) (string, bool) {
	norm := func(s string) string { return strings.Join(logoTokens(s), "") }
	if n, err := strconv.Atoi(id); err == nil {
		if dn, ok := names[n]; ok && (name == "" && title == "" || norm(dn) == norm(name) || norm(dn) == norm(title)) {
			return id, true
		}
	}
	for _, want := range []string{name, title} {
		if norm(want) == "" {
			continue
		}
		for n, dn := range names {
			if strings.EqualFold(dn, want) || norm(dn) == norm(want) {
				return strconv.Itoa(n), true
			}
		}
	}
	return "", false
}

func (m *Manager) pctvNow(ctx context.Context, base, ch, name string, now time.Time) epgResult {
	id := ch
	if names, err := m.pctvChannels(ctx, base); err == nil {
		r, ok := pctvResolve(names, ch, name, "")
		if !ok {
			return epgResult{err: fmt.Errorf("Receiver: Sender „%s“ (Nr. %s) nicht in der Senderliste des Broadway", name, ch)}
		}
		id = r
	} else {
		var ce epgCodeErr
		if errors.As(err, &ce) && (ce.code == http.StatusUnauthorized || ce.code == http.StatusForbidden) {
			return epgResult{err: fmt.Errorf("Receiver: %w", ce.err), code: ce.code}
		}
		// ohne Senderliste: Nummer aus der Adresse versuchen
	}
	q := fmt.Sprintf("?ids=%s&extended=1&start=%d&end=%d", url.QueryEscape(id), now.Add(-6*time.Hour).UnixMilli(), now.Add(8*time.Hour).UnixMilli())
	b, code, err := m.apiGet(ctx, base+"/TVC/user/data/epg"+q, nil, true)
	if err != nil {
		return epgResult{err: fmt.Errorf("Receiver: %w", err), code: code}
	}
	return parsePCTV(b, now)
}

func parsePCTV(b []byte, now time.Time) epgResult {
	var doc []struct {
		Entries []struct {
			Title            string  `json:"Title"`
			StartTime        float64 `json:"StartTime"`
			EndTime          float64 `json:"EndTime"`
			ShortDescription string  `json:"ShortDescription"`
			LongDescription  string  `json:"LongDescription"`
		} `json:"Entries"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return epgResult{err: fmt.Errorf("Receiver: keine Programmdaten (PCTV Broadway?): %v", err)}
	}
	var res epgResult
	t := now.UnixMilli()
	var nextStart float64
	nextTitle := ""
	for _, c := range doc {
		for _, e := range c.Entries {
			title := strings.TrimSpace(e.Title)
			switch {
			case title == "" || e.EndTime <= e.StartTime:
			case e.StartTime <= float64(t) && float64(t) < e.EndTime:
				short, long := strings.TrimSpace(e.ShortDescription), strings.TrimSpace(e.LongDescription)
				if len(short) > len(long) {
					short, long = long, short
				}
				if short == long || len(short) > 120 {
					short = ""
				}
				res.now = library.LiveNow{Title: title, Subtitle: short, Text: long,
					Start: int64(e.StartTime / 1000), End: int64(e.EndTime / 1000), Source: "Receiver"}
			case e.StartTime > float64(t) && (nextStart == 0 || e.StartTime < nextStart):
				nextStart, nextTitle = e.StartTime, title
			}
		}
	}
	if res.now.Title == "" {
		return epgResult{}
	}
	if ns := int64(nextStart / 1000); nextTitle != "" && ns >= res.now.End {
		res.now.NextTitle, res.now.NextStart = nextTitle, ns
	}
	return res
}

type e2Event struct {
	Title     string `json:"title"`
	ShortDesc string `json:"shortdesc"`
	LongDesc  string `json:"longdesc"`
	Begin     int64  `json:"begin_timestamp"`
	Duration  int64  `json:"duration_sec"`
}

// e2Events: erste Sendung einer Antwort von OpenWebif (ok=false ohne Daten:
// „N/A“, Beginn 0).
func e2Events(b []byte) (e2Event, bool, error) {
	var doc struct {
		Events []e2Event `json:"events"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return e2Event{}, false, err
	}
	if len(doc.Events) == 0 {
		return e2Event{}, false, nil
	}
	e := doc.Events[0]
	return e, e.Begin > 0 && e.Title != "" && e.Title != "N/A", nil
}

func parseReceiver(now, next []byte) epgResult {
	var res epgResult
	e, ok, err := e2Events(now)
	if err != nil {
		return epgResult{err: fmt.Errorf("Receiver: keine Programmdaten (OpenWebif?): %v", err)}
	}
	if !ok {
		return res
	}
	res.now = library.LiveNow{Title: strings.TrimSpace(e.Title), Subtitle: strings.TrimSpace(e.ShortDesc), Text: strings.TrimSpace(e.LongDesc),
		Start: e.Begin, End: e.Begin + e.Duration, Source: "Receiver"}
	if e.Duration <= 0 {
		res.now.End = 0
	}
	if next != nil {
		if x, ok, _ := e2Events(next); ok {
			res.now.NextTitle, res.now.NextStart = strings.TrimSpace(x.Title), x.Begin
		}
	}
	return res
}

// ---------- Hilfen ----------

var (
	brRe  = regexp.MustCompile(`(?i)<br\s*/?>|</p>`)
	tagRe = regexp.MustCompile(`<[^>]*>`)
	nlRe  = regexp.MustCompile(`\n{3,}`)
)

// plainText: HTML der Programmdaten als Text („<br/>“ → Zeilenumbruch).
func plainText(s string) string {
	s = brRe.ReplaceAllString(s, "\n")
	s = html.UnescapeString(tagRe.ReplaceAllString(s, ""))
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.TrimSpace(nlRe.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

// receiverBase: Adresse von OpenWebif für einen Sender der Senderliste –
// Angaben des Abos, Rechner (und Anmeldung, falls keine angegeben) aus der
// Stream-Adresse.
func receiverBase(a config.MediathekAbo, streamURL string) string {
	u, err := url.Parse(streamURL)
	if err != nil || u.Host == "" {
		return ""
	}
	if a.ReceiverUser == "" && u.User != nil {
		a.ReceiverUser = u.User.Username()
		a.ReceiverPass, _ = u.User.Password()
	}
	return a.ReceiverBase(u.Hostname())
}

// aboByID: Abo nach Kennung.
func (m *Manager) aboByID(id string) config.MediathekAbo {
	for _, a := range m.Cfg().Mediathek.Abos {
		if a.ID == id {
			return a
		}
	}
	return config.MediathekAbo{}
}

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Host
	}
	return raw
}
