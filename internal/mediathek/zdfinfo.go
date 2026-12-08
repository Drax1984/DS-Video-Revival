package mediathek

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"dsvideorevival/internal/library"
)

// Offizielle Staffel/Folge der ZDF-Sendungen (Feldtest 0.7.1: „Die
// Bergretter“ stand nach Jahren statt wie in der ZDF-Mediathek in „Staffel
// 18, Folge 1 …“). Die Filmliste nennt sie beim ZDF nicht im Titel; die
// ZDF-Mediathek liefert sie über api.zdf.de/graphql (videoByCanonical →
// episodeInfo, Zugang wie die ZDF-App: mediathekV2/token – so auch yt-dlp).
// Das Ergebnis wird je Sendung auf der NAS zwischengespeichert.
const (
	zdfGraphQLURL  = "https://api.zdf.de/graphql"
	zdfAppTokenURL = "https://zdf-prod-futura.zdf.de/mediathekV2/token"
	epFoundKeep    = 30 * 24 * time.Hour // Nummer gefunden: so lange gültig
	epNoneKeep     = 7 * 24 * time.Hour  // keine Nummer (Film, Extra): erst dann erneut fragen
	epForget       = 120 * 24 * time.Hour
	epBatch        = 10  // Sendungen je Anfrage
	epMaxPerRun    = 300 // Sendungen je Abgleich (Rest beim nächsten)
)

// epInfo: Staffel/Folge laut Sender (S = 0: keine), At: abgefragt (Unix).
type epInfo struct {
	S  int   `json:"s,omitempty"`
	E  int   `json:"e,omitempty"`
	At int64 `json:"at"`
}

func (i epInfo) fresh(now time.Time) bool {
	keep := epNoneKeep
	if i.S > 0 && i.E > 0 {
		keep = epFoundKeep
	}
	return now.Sub(time.Unix(i.At, 0)) < keep
}

var zdfCanonRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*[a-z0-9]$`)

// zdfCanonical: Kennung der Sendung in der ZDF-Mediathek aus der Adresse der
// Sendungsseite (…/die-bergretter-104/stimmen-der-vergangenheit-100, auch
// ältere Adressen mit .html), sonst "".
func zdfCanonical(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if h := strings.ToLower(u.Hostname()); h != "www.zdf.de" && h != "zdf.de" {
		return ""
	}
	p := strings.TrimSuffix(strings.TrimRight(u.Path, "/"), ".html")
	c := p[strings.LastIndex(p, "/")+1:]
	if !zdfCanonRe.MatchString(c) {
		return ""
	}
	return c
}

// officialNumbers trägt bei Sendungen ohne Staffel/Folge im Titel die
// Nummern des Senders ein (soweit bekannt; fehlende werden abgefragt).
func (m *Manager) officialNumbers(ctx context.Context, es []library.MediathekEntry) {
	m.loadEpisodeCache()
	now := time.Now()
	var need []string
	seen := map[string]bool{}
	for _, e := range es {
		if e.List || e.Season > 0 && e.Episode > 0 {
			continue
		}
		c := zdfCanonical(e.Website)
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		if inf, ok := m.epGet("zdf:" + c); !ok || !inf.fresh(now) {
			need = append(need, c)
		}
	}
	if len(need) > epMaxPerRun {
		need = need[:epMaxPerRun]
	}
	if len(need) > 0 {
		if err := m.zdfEpisodeInfo(ctx, need); err != nil {
			log.Printf("mediathek: ZDF Staffel/Folge: %v", err)
		}
	}
	for i := range es {
		e := &es[i]
		if e.List || e.Season > 0 && e.Episode > 0 {
			continue
		}
		if c := zdfCanonical(e.Website); c != "" {
			if inf, ok := m.epGet("zdf:" + c); ok && inf.S > 0 && inf.E > 0 {
				e.Season, e.Episode = inf.S, inf.E
			}
		}
	}
}

// sameVideo: dieselbe Sendungsseite zweimal in der Filmliste (z.B. mit
// Zusatz im Titel) – nur einmal behalten: den kürzeren Titel, sonst die
// neueste.
func sameVideo(es []library.MediathekEntry) []library.MediathekEntry {
	best := map[string]int{}
	for i, e := range es {
		if e.List || e.Website == "" {
			continue
		}
		j, ok := best[e.Website]
		if !ok {
			best[e.Website] = i
			continue
		}
		if a, b := len([]rune(e.Title)), len([]rune(es[j].Title)); a < b || a == b && e.Time > es[j].Time {
			best[e.Website] = i
		}
	}
	out := es[:0:0]
	for i, e := range es {
		if e.List || e.Website == "" || best[e.Website] == i {
			out = append(out, e)
		}
	}
	return out
}

func (m *Manager) epGet(key string) (epInfo, bool) {
	m.epMu.Lock()
	defer m.epMu.Unlock()
	inf, ok := m.epCache[key]
	return inf, ok
}

func (m *Manager) loadEpisodeCache() {
	m.epMu.Lock()
	defer m.epMu.Unlock()
	if m.epCache != nil {
		return
	}
	m.epCache = map[string]epInfo{}
	if m.EpisodeFile == "" {
		return
	}
	if b, err := os.ReadFile(m.EpisodeFile); err == nil {
		_ = json.Unmarshal(b, &m.epCache)
	}
}

// saveEpisodeCache schreibt den Zwischenspeicher (alte Einträge fallen weg).
func (m *Manager) saveEpisodeCache() {
	m.epMu.Lock()
	defer m.epMu.Unlock()
	if !m.epDirty || m.EpisodeFile == "" {
		return
	}
	cut := time.Now().Add(-epForget).Unix()
	for k, v := range m.epCache {
		if v.At < cut {
			delete(m.epCache, k)
		}
	}
	b, err := json.Marshal(m.epCache)
	if err == nil {
		_ = os.MkdirAll(filepath.Dir(m.EpisodeFile), 0o750)
		tmp := m.EpisodeFile + ".tmp"
		if err = os.WriteFile(tmp, b, 0o640); err == nil {
			err = os.Rename(tmp, m.EpisodeFile)
		}
	}
	if err != nil {
		log.Printf("mediathek: Staffel/Folge speichern: %v", err)
		return
	}
	m.epDirty = false
}

// zdfEpisodeInfo fragt Staffel/Folge in Paketen ab (mehrere Sendungen je
// Anfrage, bei Ablehnung einzeln wie die ZDF-Mediathek).
func (m *Manager) zdfEpisodeInfo(ctx context.Context, canons []string) error {
	single := false
	for start := 0; start < len(canons); start += epBatch {
		if start > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(300 * time.Millisecond):
			}
		}
		batch := canons[start:min(start+epBatch, len(canons))]
		var res map[string]epInfo
		var err error
		if !single {
			if res, err = m.zdfQuery(ctx, batch); err != nil && !errors.Is(err, errZDFAuth) {
				log.Printf("mediathek: ZDF Staffel/Folge gesammelt: %v – einzeln", err)
				single = true
			}
		}
		if single {
			res = map[string]epInfo{}
			for _, c := range batch {
				r, e := m.zdfQuery(ctx, []string{c})
				if e != nil {
					err = e
					break
				}
				err = nil
				for k, v := range r {
					res[k] = v
				}
			}
		}
		if err != nil {
			return err
		}
		now := time.Now().Unix()
		m.epMu.Lock()
		for c, inf := range res {
			inf.At = now
			m.epCache["zdf:"+c] = inf
			m.epDirty = true
		}
		m.epMu.Unlock()
	}
	return nil
}

var errZDFAuth = errors.New("ZDF: Zugang abgelehnt")

// zdfQuery: Staffel/Folge der Sendungen; Ergebnis nur für beantwortete
// Kennungen (fehlt eine in der Antwort mit Fehler, wird sie später erneut
// gefragt). Eine Kennung: dieselbe Abfrage wie die ZDF-Mediathek
// (VideoByCanonical), mehrere: je Sendung ein Feld v0, v1, ….
func (m *Manager) zdfQuery(ctx context.Context, canons []string) (map[string]epInfo, error) {
	var q strings.Builder
	vars := map[string]string{}
	op := "VideoByCanonical"
	const fields = `{ canonical episodeInfo { episodeNumber seasonNumber } }`
	if len(canons) == 1 {
		q.WriteString(`query VideoByCanonical($canonical: String!) { videoByCanonical(canonical: $canonical) ` + fields + ` }`)
		vars["canonical"] = canons[0]
	} else {
		op = "EpisodeNumbers"
		var params, sel []string
		for i, c := range canons {
			params = append(params, fmt.Sprintf("$c%d: String!", i))
			sel = append(sel, fmt.Sprintf("v%d: videoByCanonical(canonical: $c%d) %s", i, i, fields))
			vars[fmt.Sprintf("c%d", i)] = c
		}
		q.WriteString("query EpisodeNumbers(" + strings.Join(params, ", ") + ") { " + strings.Join(sel, " ") + " }")
	}
	body, _ := json.Marshal(map[string]any{"operationName": op, "query": q.String(), "variables": vars})
	gql := m.ZDFGraphQLURL
	if gql == "" {
		gql = zdfGraphQLURL
	}
	for try := 0; try < 2; try++ {
		tok, err := m.zdfAPIToken(ctx)
		if err != nil {
			return nil, err
		}
		b, code, err := m.apiDo(ctx, http.MethodPost, gql, body, map[string]string{"Api-Auth": tok,
			"Apollo-Require-Preflight": "true", "Content-Type": "application/json"}, false)
		if code == http.StatusUnauthorized || code == http.StatusForbidden {
			m.epMu.Lock()
			m.zdfAppTok = "" // abgelaufen: neu holen
			m.epMu.Unlock()
			continue
		}
		if err != nil {
			return nil, err
		}
		return parseZDFEpisodes(b, canons)
	}
	return nil, errZDFAuth
}

func parseZDFEpisodes(b []byte, canons []string) (map[string]epInfo, error) {
	var doc struct {
		Data   map[string]json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
			Path    []any  `json:"path"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("ZDF: Antwort unlesbar: %v", err)
	}
	if doc.Data == nil {
		msg := "keine Daten"
		if len(doc.Errors) > 0 {
			msg = doc.Errors[0].Message
		}
		return nil, fmt.Errorf("ZDF: %s", msg)
	}
	failed := map[string]bool{}
	for _, e := range doc.Errors {
		if len(e.Path) > 0 {
			if s, ok := e.Path[0].(string); ok {
				failed[s] = true
			}
		}
	}
	out := map[string]epInfo{}
	for i, c := range canons {
		key := "videoByCanonical"
		if len(canons) > 1 {
			key = "v" + strconv.Itoa(i)
		}
		raw, ok := doc.Data[key]
		if !ok || failed[key] {
			continue
		}
		var v *struct {
			EpisodeInfo *struct {
				EpisodeNumber flexInt `json:"episodeNumber"`
				SeasonNumber  flexInt `json:"seasonNumber"`
			} `json:"episodeInfo"`
		}
		if json.Unmarshal(raw, &v) != nil {
			continue
		}
		inf := epInfo{}
		if v != nil && v.EpisodeInfo != nil {
			inf.S, inf.E = int(v.EpisodeInfo.SeasonNumber), int(v.EpisodeInfo.EpisodeNumber)
			if inf.S <= 0 || inf.E <= 0 || inf.S > 9999 || inf.E > 9999 {
				inf = epInfo{}
			}
		}
		out[c] = inf
	}
	return out, nil
}

// zdfAPIToken: Zugang wie die ZDF-App (mediathekV2/token), sonst wie die
// Website (Schlüssel aus zdf.de/live-tv, siehe zdfToken). Ergebnis mit Typ
// („Bearer …“) für den Kopf Api-Auth.
func (m *Manager) zdfAPIToken(ctx context.Context) (string, error) {
	m.epMu.Lock()
	tok, exp := m.zdfAppTok, m.zdfAppExp
	m.epMu.Unlock()
	if tok != "" && time.Now().Unix() < exp-60 {
		return tok, nil
	}
	tu := m.ZDFTokenURL
	if tu == "" {
		tu = zdfAppTokenURL
	}
	b, _, err := m.apiGet(ctx, tu, nil, false)
	if err == nil {
		var t struct {
			Type    string  `json:"type"`
			Token   string  `json:"token"`
			Expires flexInt `json:"expires"`
		}
		if err = json.Unmarshal(b, &t); err == nil && t.Token != "" {
			typ := t.Type
			if typ == "" {
				typ = "Bearer"
			}
			exp := int64(t.Expires)
			if now := time.Now().Unix(); exp < now || exp > now+7*86400 {
				exp = now + 3600
			}
			m.epMu.Lock()
			m.zdfAppTok, m.zdfAppExp = typ+" "+t.Token, exp
			m.epMu.Unlock()
			return typ + " " + t.Token, nil
		}
		if err == nil {
			err = errors.New("kein Schlüssel in der Antwort")
		}
	}
	web, err2 := m.zdfToken(ctx)
	if err2 != nil {
		return "", fmt.Errorf("ZDF: Zugang nicht erhalten (%v; %v)", err, err2)
	}
	return "Bearer " + web, nil
}
