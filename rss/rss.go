package rss

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/outbound"
)

type Item struct {
	GUID        string
	Title       string
	DownloadURL string
}

type Client struct {
	HTTP *http.Client
}

func NewClient() *Client {
	return &Client{
		HTTP: outbound.Client(30 * time.Second),
	}
}

func (c *Client) Fetch(ctx context.Context, feedURL string) ([]Item, error) {
	parsed, err := url.Parse(strings.TrimSpace(feedURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("rss: feed URL must use http or https")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, fmt.Errorf("rss build request: %w", err)
	}
	req.Header.Set("User-Agent", "Magneto/1.0 (+RSS)")
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml, text/xml, */*")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("rss fetch: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("rss fetch returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, fmt.Errorf("rss read body: %w", err)
	}

	return Parse(body)
}

type rssDocument struct {
	XMLName xml.Name `xml:"rss"`
	Channel struct {
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
}

type rssItem struct {
	Title      string         `xml:"title"`
	Link       string         `xml:"link"`
	GUID       string         `xml:"guid"`
	Enclosures []rssEnclosure `xml:"enclosure"`
}

type rssEnclosure struct {
	URL  string `xml:"url,attr"`
	Type string `xml:"type,attr"`
}

type atomFeed struct {
	XMLName xml.Name    `xml:"feed"`
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	ID    string     `xml:"id"`
	Title string     `xml:"title"`
	Links []atomLink `xml:"link"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

func Parse(data []byte) ([]Item, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("rss: empty feed")
	}

	var doc rssDocument
	if err := xml.Unmarshal(trimmed, &doc); err == nil && doc.XMLName.Local == "rss" {
		items := make([]Item, 0, len(doc.Channel.Items))
		for _, it := range doc.Channel.Items {
			dl := pickRSSDownloadURL(it)
			if dl == "" {
				continue
			}
			guid := strings.TrimSpace(it.GUID)
			if guid == "" {
				guid = dl
			}
			items = append(items, Item{
				GUID:        normalizeGUID(guid),
				Title:       strings.TrimSpace(it.Title),
				DownloadURL: dl,
			})
		}
		return items, nil
	}

	var feed atomFeed
	if err := xml.Unmarshal(trimmed, &feed); err == nil && feed.XMLName.Local == "feed" {
		items := make([]Item, 0, len(feed.Entries))
		for _, entry := range feed.Entries {
			dl := pickAtomDownloadURL(entry)
			if dl == "" {
				continue
			}
			guid := strings.TrimSpace(entry.ID)
			if guid == "" {
				guid = dl
			}
			items = append(items, Item{
				GUID:        normalizeGUID(guid),
				Title:       strings.TrimSpace(entry.Title),
				DownloadURL: dl,
			})
		}
		return items, nil
	}

	return nil, errors.New("rss: unrecognized XML feed format (expected RSS 2.0 or Atom)")
}

func pickRSSDownloadURL(it rssItem) string {
	// Prefer torrent/magnet enclosures, then any enclosure, then link...
	for _, enc := range it.Enclosures {
		u := strings.TrimSpace(enc.URL)
		if u == "" {
			continue
		}
		lowerType := strings.ToLower(enc.Type)
		isTorrentPath := false
		if parsed, err := url.Parse(u); err == nil {
			isTorrentPath = strings.HasSuffix(strings.ToLower(parsed.Path), ".torrent")
		}
		if strings.HasPrefix(strings.ToLower(u), "magnet:?") || strings.Contains(lowerType, "bittorrent") || isTorrentPath {
			return u
		}
	}
	for _, enc := range it.Enclosures {
		if u := strings.TrimSpace(enc.URL); u != "" {
			return u
		}
	}
	return strings.TrimSpace(it.Link)
}

func pickAtomDownloadURL(entry atomEntry) string {
	for _, l := range entry.Links {
		href := strings.TrimSpace(l.Href)
		if href == "" {
			continue
		}
		if strings.EqualFold(l.Rel, "enclosure") {
			return href
		}
	}
	for _, l := range entry.Links {
		href := strings.TrimSpace(l.Href)
		if href == "" {
			continue
		}
		if l.Rel == "" || strings.EqualFold(l.Rel, "alternate") {
			return href
		}
	}
	if len(entry.Links) > 0 {
		return strings.TrimSpace(entry.Links[0].Href)
	}
	return ""
}

func normalizeGUID(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) <= 400 {
		return raw
	}
	sum := sha256.Sum256([]byte(raw))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// MatchesKeywords evaluates put.io-style filter expressions:
// Case-insensitive, comma (,) = OR between clauses, ampersand (&) = AND within a clause.
func MatchesKeywords(title, includeExpr, excludeExpr string) bool {
	lowerTitle := strings.ToLower(title)

	if strings.TrimSpace(includeExpr) != "" && !matchesExpression(lowerTitle, includeExpr) {
		return false
	}
	if strings.TrimSpace(excludeExpr) != "" && matchesExpression(lowerTitle, excludeExpr) {
		return false
	}

	return true
}

func matchesExpression(lowerTitle, expr string) bool {
	clauses := strings.Split(expr, ",")
	for _, clause := range clauses {
		clause = strings.TrimSpace(clause)
		if clause == "" {
			continue
		}

		terms := strings.Split(clause, "&")
		allMatched := true
		hasTerm := false
		for _, term := range terms {
			term = strings.ToLower(strings.TrimSpace(term))
			if term == "" {
				continue
			}
			hasTerm = true
			if !strings.Contains(lowerTitle, term) {
				allMatched = false
				break
			}
		}

		if hasTerm && allMatched {
			return true
		}
	}

	return false
}
