package rss_test

import (
	"strings"
	"testing"

	"app/rss"
)

func TestParseRSS20PrefersTorrentAndMagnetEnclosures(t *testing.T) {
	xmlData := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title>Linux Releases</title>
    <item>
      <title>Ubuntu 24.04 LTS 1080p</title>
      <link>https://example.com/posts/ubuntu</link>
      <guid>ubuntu-2404</guid>
      <enclosure url="https://example.com/files/ubuntu.torrent" type="application/x-bittorrent" length="12345" />
    </item>
    <item>
      <title>Debian 12 Netinst</title>
      <link>https://example.com/posts/debian</link>
      <enclosure url="magnet:?xt=urn:btih:FDC89A91D4CE8BB1F64A4A73346A6DD0F73D8865&amp;dn=Debian" type="application/x-bittorrent" />
    </item>
    <item>
      <title>Release Notes Video</title>
      <link>https://www.youtube.com/watch?v=dQw4w9WgXcQ</link>
      <guid>yt-video-1</guid>
    </item>
  </channel>
</rss>`

	items, err := rss.Parse([]byte(xmlData))
	if err != nil {
		t.Fatalf("Parse RSS 2.0 failed: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(items))
	}

	if items[0].DownloadURL != "https://example.com/files/ubuntu.torrent" || items[0].GUID != "ubuntu-2404" {
		t.Fatalf("unexpected item 0: %+v", items[0])
	}
	if !strings.HasPrefix(items[1].DownloadURL, "magnet:?xt=urn:btih:FDC89A91") {
		t.Fatalf("unexpected item 1 download URL: %+v", items[1])
	}
	if items[2].DownloadURL != "https://www.youtube.com/watch?v=dQw4w9WgXcQ" {
		t.Fatalf("unexpected item 2 download URL: %+v", items[2])
	}
}

func TestParseAtomYouTubeFeed(t *testing.T) {
	atomData := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Tech Channel</title>
  <entry>
    <id>yt:video:abc123XYZ</id>
    <title>Go 1.25 Deep Dive</title>
    <link rel="alternate" href="https://www.youtube.com/watch?v=abc123XYZ"/>
  </entry>
  <entry>
    <id>pod:ep:42</id>
    <title>Episode 42</title>
    <link rel="alternate" href="https://example.com/ep/42"/>
    <link rel="enclosure" href="https://cdn.example.com/ep42.mp3" type="audio/mpeg"/>
  </entry>
</feed>`

	items, err := rss.Parse([]byte(atomData))
	if err != nil {
		t.Fatalf("Parse Atom failed: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}

	if items[0].GUID != "yt:video:abc123XYZ" || items[0].DownloadURL != "https://www.youtube.com/watch?v=abc123XYZ" {
		t.Fatalf("unexpected atom item 0: %+v", items[0])
	}
	if items[1].DownloadURL != "https://cdn.example.com/ep42.mp3" {
		t.Fatalf("expected enclosure link to win, got %+v", items[1])
	}
}

func TestMatchesKeywordsPutioSyntax(t *testing.T) {
	cases := []struct {
		name    string
		title   string
		include string
		exclude string
		want    bool
	}{
		{
			name:  "empty filters match everything",
			title: "Anything goes",
			want:  true,
		},
		{
			name:    "comma OR matches case-insensitively",
			title:   "Live JAZZ Session MP3",
			include: "720p,jazz,flac",
			want:    true,
		},
		{
			name:    "ampersand AND requires all terms in clause",
			title:   "Foobar S01E02 1080p",
			include: "foobar&720p",
			want:    false,
		},
		{
			name:    "mixed OR and AND matches second clause",
			title:   "Foobar S01E02 720p WEB-DL",
			include: "barbaz&1080p, foobar & 720p",
			want:    true,
		},
		{
			name:    "exclude overrides include match",
			title:   "Foobar S01E02 720p CAM",
			include: "foobar&720p",
			exclude: "cam,ts&rip",
			want:    false,
		},
		{
			name:    "exclude AND only blocks when all exclude terms present",
			title:   "Foobar S01E02 720p Sampleless",
			include: "foobar&720p",
			exclude: "cam&rip,beta&preview",
			want:    true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := rss.MatchesKeywords(tc.title, tc.include, tc.exclude)
			if got != tc.want {
				t.Fatalf("MatchesKeywords(%q, %q, %q) = %v, want %v", tc.title, tc.include, tc.exclude, got, tc.want)
			}
		})
	}
}
