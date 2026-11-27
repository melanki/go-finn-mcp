// Package finn fetches and parses public pages and endpoints on FINN.no.
package finn

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const (
	// DefaultBaseURL is the FINN.no site root.
	DefaultBaseURL = "https://www.finn.no"

	defaultUserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/146.0 Safari/537.36"

	// Search pages are around 1-2 MB; anything far beyond that is not a page we can use.
	maxBodyBytes = 16 << 20
)

// ErrNotFound is returned when FINN answers 404 or 410, typically for a removed listing.
var ErrNotFound = errors.New("not found on FINN.no")

// Client talks to FINN.no. The zero value is not usable; use NewClient.
type Client struct {
	BaseURL   string
	UserAgent string
	HTTP      *http.Client
}

// NewClient returns a client with sensible timeouts that only follows redirects within BaseURL's host.
func NewClient() *Client {
	c := &Client{BaseURL: DefaultBaseURL, UserAgent: defaultUserAgent}
	c.HTTP = &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if !c.sameHost(req.URL) {
				return fmt.Errorf("refusing redirect to %s", req.URL.Host)
			}
			return nil
		},
	}
	return c
}

func (c *Client) sameHost(u *url.URL) bool {
	base, err := url.Parse(c.BaseURL)
	return err == nil && u.Host == base.Host
}

// get fetches path (relative to BaseURL) and returns the body and the final URL after redirects.
func (c *Client) get(ctx context.Context, path string) ([]byte, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept-Language", "nb-NO,nb;q=0.9,no;q=0.8,en;q=0.5")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return nil, nil, ErrNotFound
	case resp.StatusCode != http.StatusOK:
		return nil, nil, fmt.Errorf("FINN.no returned HTTP %d for %s", resp.StatusCode, path)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if len(body) > maxBodyBytes {
		return nil, nil, fmt.Errorf("response from %s is larger than %d bytes", path, maxBodyBytes)
	}
	return body, resp.Request.URL, nil
}
