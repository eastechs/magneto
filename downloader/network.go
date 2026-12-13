package downloader

import (
	"net"
	"net/netip"
	"net/url"

	"github.com/anacrolix/torrent/iplist"

	"app/outbound"
)

type privateNetworks struct{}

func (privateNetworks) NumRanges() int { return 1 }
func (privateNetworks) Lookup(ip net.IP) (iplist.Range, bool) {
	addr, ok := netip.AddrFromSlice(ip)
	return iplist.Range{First: ip, Last: ip, Description: "non-public destination"}, !ok || !outbound.Public(addr)
}

func trackerIPs(u *url.URL) ([]net.IP, error) {
	ips, err := net.LookupIP(u.Hostname())
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if _, blocked := (privateNetworks{}).Lookup(ip); blocked {
			return nil, outbound.ErrPrivate
		}
	}
	return ips, nil
}
