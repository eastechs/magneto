package outbound

import (
	"errors"
	"net/http"
	"net/netip"
	"testing"
	"time"
)

func TestOnlyPublicAddresses(t *testing.T) {
	for _, s := range []string{"::", "::1", "127.0.0.1", "::ffff:127.0.0.1", "0.0.0.0", "10.1.1.1", "169.254.169.254", "168.63.129.16", "100.64.0.1", "192.168.1.2", "172.20.10.1", "fe80::12", "fd01::a", "64:ff9b::a00:1", "224.0.0.1"} {
		if Public(netip.MustParseAddr(s)) {
			t.Errorf("accepted %s", s)
		}
	}
	for _, s := range []string{"1.1.1.1", "2606:4700:4700::1111"} {
		if !Public(netip.MustParseAddr(s)) {
			t.Errorf("blocked public IP %s", s)
		}
	}
}
func TestPublicClientPolicy(t *testing.T) {
	c := Client(time.Second)
	_, err := c.Get("http://127.0.0.1/")
	if !errors.Is(err, ErrPrivate) {
		t.Fatalf("local dial: %v", err)
	}
	origin, _ := http.NewRequest("GET", "https://public.example", nil)
	next, _ := http.NewRequest("GET", "http://public.example", nil)
	if c.CheckRedirect(next, []*http.Request{origin}) == nil {
		t.Fatal("allowed TLS downgrade")
	}
	if Webhook("http://example.com") || Webhook("https://secret@example.com") || !Webhook("https://hooks.example.com/abc") {
		t.Fatal("invalid webhook policy")
	}
}
