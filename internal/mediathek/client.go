// Package mediathek bindet die öffentlich-rechtlichen Mediatheken (ARD, ZDF,
// arte, 3sat, KiKA, Dritte, ORF, SRF …) über MediathekViewWeb ein: Suche nach
// Sendungen (Themen) und Abos, deren Folgen als Serien in einer eigenen
// Bibliothek erscheinen. Gespielt wird direkt aus der Mediathek.
package mediathek

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// DefaultAPI: Suchschnittstelle von MediathekViewWeb (POST, JSON als text/plain).
const DefaultAPI = "https://mediathekviewweb.de/api/query"

// Client fragt MediathekViewWeb ab.
type Client struct {
	API       string
	UserAgent string
	HTTP      *http.Client
}

// NewClient mit Standardadresse und Zeitlimit.
func NewClient(userAgent string) *Client {
	return &Client{API: DefaultAPI, UserAgent: userAgent, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

type query struct {
	Fields []string `json:"fields"`
	Query  string   `json:"query"`
}

type request struct {
	Queries     []query `json:"queries"`
	SortBy      string  `json:"sortBy"`
	SortOrder   string  `json:"sortOrder"`
	Future      bool    `json:"future"`
	Offset      int     `json:"offset"`
	Size        int     `json:"size"`
	DurationMin int     `json:"duration_min,omitempty"`
}

// Entry: ein Eintrag der Filmliste.
type Entry struct {
	ID          string  `json:"id"`
	Channel     string  `json:"channel"`
	Topic       string  `json:"topic"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Timestamp   int64   `json:"timestamp"`
	Duration    flexInt `json:"duration"` // Sekunden
	Size        flexInt `json:"size"`
	URLWebsite  string  `json:"url_website"`
	URLSubtitle string  `json:"url_subtitle"`
	URLVideo    string  `json:"url_video"`
	URLLow      string  `json:"url_video_low"`
	URLHD       string  `json:"url_video_hd"`
}

// flexInt: Zahl, die auch als Text oder leer kommen kann.
type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		*f = 0
		return nil
	}
	*f = flexInt(n)
	return nil
}

type response struct {
	Result *struct {
		Results   []Entry `json:"results"`
		QueryInfo struct {
			TotalResults int `json:"totalResults"`
		} `json:"queryInfo"`
	} `json:"result"`
	Err json.RawMessage `json:"err"`
}

// query sendet eine Suche.
func (c *Client) query(ctx context.Context, r request) ([]Entry, int, error) {
	body, _ := json.Marshal(r)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.API, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "text/plain") // so erwartet es MediathekViewWeb
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("MediathekViewWeb nicht erreichbar: %w", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("MediathekViewWeb antwortet %s", resp.Status)
	}
	var out response
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, 0, fmt.Errorf("MediathekViewWeb: unerwartete Antwort: %w", err)
	}
	if len(out.Err) > 0 && string(out.Err) != "null" && string(out.Err) != "[]" {
		return nil, 0, fmt.Errorf("MediathekViewWeb: %s", strings.Trim(string(out.Err), "[]\""))
	}
	if out.Result == nil {
		return nil, 0, errors.New("MediathekViewWeb: Antwort ohne Ergebnis")
	}
	for i := range out.Result.Results {
		e := &out.Result.Results[i]
		e.URLLow, e.URLHD = expandURL(e.URLVideo, e.URLLow), expandURL(e.URLVideo, e.URLHD)
	}
	return out.Result.Results, out.Result.QueryInfo.TotalResults, nil
}

// expandURL: Adressen der Filmliste können als „Länge|Rest“ relativ zur
// normalen Adresse stehen (Format von MediathekView).
func expandURL(base, u string) string {
	if u == "" || strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}
	if i := strings.IndexByte(u, '|'); i > 0 {
		if n, err := strconv.Atoi(u[:i]); err == nil && n >= 0 && n <= len(base) {
			return base[:n] + u[i+1:]
		}
	}
	return ""
}

// TopicHit: eine Sendung (Thema) eines Senders in den Suchergebnissen.
type TopicHit struct {
	Channel string `json:"channel"`
	Topic   string `json:"topic"`
	Count   int    `json:"count"`
	Newest  int64  `json:"newest"`
	Example string `json:"example"` // Titel der neuesten Folge
}

// Topics sucht Sendungen (Themen) zu einem Suchbegriff.
func (c *Client) Topics(ctx context.Context, term string) ([]TopicHit, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return nil, errors.New("Suchbegriff fehlt")
	}
	es, _, err := c.query(ctx, request{Queries: []query{{Fields: []string{"topic"}, Query: term}},
		SortBy: "timestamp", SortOrder: "desc", Size: 300})
	if err != nil {
		return nil, err
	}
	idx := map[string]int{}
	var out []TopicHit
	for _, e := range es {
		k := strings.ToLower(e.Channel + "|" + e.Topic)
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, TopicHit{Channel: e.Channel, Topic: e.Topic, Newest: e.Timestamp, Example: e.Title})
		}
		out[i].Count++
	}
	return out, nil
}

// Fetch lädt die Einträge eines Themas (neueste zuerst, höchstens max).
// channel/title schränken ein (leer = alle); minSec: Mindestlänge;
// since: nur Sendungen ab diesem Zeitpunkt (0 = alle).
func (c *Client) Fetch(ctx context.Context, topic, channel, title string, minSec int, since int64, max int) ([]Entry, error) {
	qs := []query{{Fields: []string{"topic"}, Query: topic}}
	if channel != "" {
		qs = append(qs, query{Fields: []string{"channel"}, Query: channel})
	}
	if title != "" {
		qs = append(qs, query{Fields: []string{"title"}, Query: title})
	}
	const size = 100
	var all []Entry
	for off := 0; off < max; off += size {
		es, total, err := c.query(ctx, request{Queries: qs, SortBy: "timestamp", SortOrder: "desc", Offset: off, Size: size, DurationMin: minSec})
		if err != nil {
			return nil, err
		}
		all = append(all, es...)
		if len(es) < size || off+size >= total {
			break
		}
		if since > 0 && es[len(es)-1].Timestamp < since {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(300 * time.Millisecond): // höflich gegenüber dem Dienst
		}
	}
	return all, nil
}
