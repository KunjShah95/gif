package websearch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

const maxFetchBytes = 2 << 20

// ErrBlockedAddress is returned when a URL resolves to a private network.
var ErrBlockedAddress = errors.New("blocked: address is private, loopback or link-local")

// blockedIP reports addresses web_fetch must never connect to (SSRF defence):
// loopback, private ranges, link-local (cloud metadata lives at 169.254.x.x),
// unspecified, multicast and carrier-grade NAT.
func blockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1]&0xC0 == 64 { // 100.64.0.0/10
		return true
	}
	return false
}

// safeClient connects only to public addresses. The check runs in the dialer's
// Control hook, i.e. on the IP actually being connected to, so DNS rebinding
// and redirects to internal hosts are blocked too.
func safeClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(network, address string, _ syscall.RawConn) error {
			if allowPrivate {
				return nil
			}
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			if blockedIP(net.ParseIP(host)) {
				return ErrBlockedAddress
			}
			return nil
		},
	}
	return &http.Client{
		Timeout:   20 * time.Second,
		Transport: &http.Transport{DialContext: dialer.DialContext, Proxy: http.ProxyFromEnvironment},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return errors.New("redirect to non-http URL")
			}
			return nil
		},
	}
}

// Fetch downloads one http(s) page and returns readable text (capped) wrapped
// as untrusted. allowPrivate exists only for tests.
func Fetch(ctx context.Context, rawURL string, allowPrivate bool) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("web_fetch: need an absolute http(s) URL, got %q", rawURL)
	}
	if u.User != nil {
		return "", fmt.Errorf("web_fetch: URLs with embedded credentials are refused")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; gif-agent)")
	req.Header.Set("Accept", "text/html,text/plain,application/json;q=0.9,*/*;q=0.5")
	resp, err := safeClient(allowPrivate).Do(req)
	if err != nil {
		if errors.Is(err, ErrBlockedAddress) || strings.Contains(err.Error(), ErrBlockedAddress.Error()) {
			return "", fmt.Errorf("web_fetch: %w", ErrBlockedAddress)
		}
		return "", fmt.Errorf("web_fetch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return "", fmt.Errorf("web_fetch: http %d", resp.StatusCode)
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, maxFetchBytes))
	body := string(data)
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "html") || strings.Contains(strings.ToLower(body[:min(len(body), 512)]), "<html") {
		body = HTMLToText(body)
	}
	if len(body) > 9000 {
		body = body[:9000] + "\n…[truncated]"
	}
	return Untrusted("web_fetch "+u.String(), body), nil
}
