package finn

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

// Market is a searchable part of FINN.no that shares the common search page format.
type Market struct {
	Name        string
	Path        string
	Description string
}

// Markets lists the supported markets. Real estate and jobs use a different page format and are not included.
var Markets = []Market{
	{"torget", "/recommerce/forsale/search", "Torget: secondhand and new goods (electronics, furniture, clothes, sport, ...)"},
	{"car", "/mobility/search/car", "Cars"},
	{"mc", "/mobility/search/mc", "Motorcycles, mopeds, ATVs and snowmobiles"},
	{"caravan", "/mobility/search/caravan", "Caravans and motorhomes"},
	{"boat", "/mobility/search/boat", "Boats"},
	{"construction", "/mobility/search/b2b/construction", "Construction machinery (excavators, loaders, forklifts, ...)"},
	{"truck", "/mobility/search/b2b/truck", "Trucks"},
	{"bus", "/mobility/search/b2b/bus", "Buses"},
	{"tractor", "/mobility/search/b2b/agriculturetractor", "Agricultural tractors"},
	{"combine", "/mobility/search/b2b/agriculturecombines", "Combine harvesters"},
	{"agri_tools", "/mobility/search/b2b/agriculturetools", "Agricultural implements"},
}

// MarketNames returns the names of all supported markets.
func MarketNames() []string {
	names := make([]string, len(Markets))
	for i, m := range Markets {
		names[i] = m.Name
	}
	return names
}

func lookupMarket(name string) (Market, error) {
	for _, m := range Markets {
		if m.Name == name {
			return m, nil
		}
	}
	return Market{}, fmt.Errorf("unknown market %q (valid: %s)", name, strings.Join(MarketNames(), ", "))
}

// SearchRequest describes a search in one market.
type SearchRequest struct {
	Market  string
	Query   string
	Sort    string
	Page    int
	Filters map[string][]string
}

func (r SearchRequest) path() (string, error) {
	m, err := lookupMarket(r.Market)
	if err != nil {
		return "", err
	}
	v := url.Values{}
	for k, vals := range r.Filters {
		for _, s := range vals {
			if s != "" {
				v.Add(k, s)
			}
		}
	}
	if r.Query != "" {
		v.Set("q", r.Query)
	}
	if r.Sort != "" {
		v.Set("sort", r.Sort)
	}
	if r.Page > 1 {
		v.Set("page", strconv.Itoa(r.Page))
	}
	if len(v) == 0 {
		return m.Path, nil
	}
	return m.Path + "?" + v.Encode(), nil
}

// searchState is the search result object FINN embeds in its search pages.
type searchState struct {
	Docs     []map[string]any `json:"docs"`
	Filters  []rawFilter      `json:"filters"`
	Metadata struct {
		ResultSize struct {
			MatchCount int `json:"match_count"`
		} `json:"result_size"`
		Paging struct {
			Current int `json:"current"`
			Last    int `json:"last"`
		} `json:"paging"`
		Sort string `json:"sort"`
	} `json:"metadata"`
}

type sortOption struct {
	Sort        string `json:"sort"`
	Description string `json:"description"`
}

type rawFilter struct {
	Name        string          `json:"name"`
	DisplayName string          `json:"display_name"`
	Type        string          `json:"type"`
	Items       []rawFilterItem `json:"filter_items"`
	MinValue    *float64        `json:"min_value"`
	MaxValue    *float64        `json:"max_value"`
	Unit        string          `json:"unit"`
	NameFrom    string          `json:"name_from"`
	NameTo      string          `json:"name_to"`
}

type rawFilterItem struct {
	DisplayName string          `json:"display_name"`
	Name        string          `json:"name"`
	Value       string          `json:"value"`
	Hits        int             `json:"hits"`
	Selected    bool            `json:"selected"`
	Items       []rawFilterItem `json:"filter_items"`
}

// pageState is what we need from one search page.
type pageState struct {
	search *searchState
	sorts  []sortOption
}

// The search page carries its application state as base64-encoded JSON inside a <script> tag,
// holding a list of cached queries. The one scoped "search" has results, filters and paging.
func parseSearchPage(html []byte) (*pageState, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(html))
	if err != nil {
		return nil, err
	}
	ps := &pageState{}
	doc.Find("script").EachWithBreak(func(_ int, s *goquery.Selection) bool {
		text := strings.TrimSpace(s.Text())
		if !strings.HasPrefix(text, "ey") { // base64 of `{"`
			return true
		}
		raw, err := base64.StdEncoding.DecodeString(text)
		if err != nil {
			return true
		}
		var blob struct {
			Queries []struct {
				QueryKey []json.RawMessage `json:"queryKey"`
				State    struct {
					Data json.RawMessage `json:"data"`
				} `json:"state"`
			} `json:"queries"`
		}
		if json.Unmarshal(raw, &blob) != nil {
			return true
		}
		for _, q := range blob.Queries {
			if len(q.QueryKey) == 0 {
				continue
			}
			var key struct {
				Scope string `json:"scope"`
			}
			_ = json.Unmarshal(q.QueryKey[0], &key)
			switch key.Scope {
			case "search":
				var st searchState
				if json.Unmarshal(q.State.Data, &st) == nil && st.Docs != nil {
					ps.search = &st
				}
			case "sort":
				_ = json.Unmarshal(q.State.Data, &ps.sorts)
			}
		}
		return ps.search == nil
	})
	if ps.search == nil {
		return nil, errors.New("could not find search results in the FINN.no page (the page layout may have changed)")
	}
	return ps, nil
}

// Price is an asking price.
type Price struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency,omitempty"`
}

// Listing is a compact search hit.
type Listing struct {
	FinnCode   string         `json:"finn_code"`
	Title      string         `json:"title"`
	URL        string         `json:"url"`
	Price      *Price         `json:"price,omitempty"`
	Location   string         `json:"location,omitempty"`
	Published  string         `json:"published,omitempty"`
	Labels     []string       `json:"labels,omitempty"`
	Image      string         `json:"image,omitempty"`
	Attributes map[string]any `json:"attributes,omitempty" jsonschema:"market-specific fields such as year, mileage, make, model, fuel, dealer_segment"`
}

// SearchResult is one page of search hits.
type SearchResult struct {
	SearchURL    string    `json:"search_url"`
	TotalMatches int       `json:"total_matches"`
	Page         int       `json:"page"`
	TotalPages   int       `json:"total_pages"`
	Sort         string    `json:"sort,omitempty"`
	Listings     []Listing `json:"listings"`
}

// Search runs a search and returns compact listings.
func (c *Client) Search(ctx context.Context, req SearchRequest) (*SearchResult, error) {
	path, err := req.path()
	if err != nil {
		return nil, err
	}
	body, _, err := c.get(ctx, path)
	if err != nil {
		return nil, err
	}
	ps, err := parseSearchPage(body)
	if err != nil {
		return nil, err
	}
	st := ps.search
	res := &SearchResult{
		SearchURL:    c.BaseURL + path,
		TotalMatches: st.Metadata.ResultSize.MatchCount,
		Page:         st.Metadata.Paging.Current,
		TotalPages:   st.Metadata.Paging.Last,
		Sort:         st.Metadata.Sort,
		Listings:     make([]Listing, 0, len(st.Docs)),
	}
	for _, d := range st.Docs {
		res.Listings = append(res.Listings, compactDoc(d))
	}
	return res, nil
}

// Fields of a search doc that are either mapped onto Listing or are presentation noise.
var docHandled = map[string]bool{
	"id": true, "ad_id": true, "heading": true, "canonical_url": true, "price": true, "location": true,
	"timestamp": true, "labels": true, "image": true, "image_urls": true, "type": true, "main_search_key": true,
	"flags": true, "coordinates": true, "ad_type": true, "extras": true, "metadata": true, "facade_title": true,
	"service_documents": true, "used_car_of_the_year": true, "distance": true, "price_unit": true,
}

func compactDoc(d map[string]any) Listing {
	l := Listing{
		FinnCode: stringOf(d["id"]),
		Title:    stringOf(d["heading"]),
		URL:      stringOf(d["canonical_url"]),
		Location: stringOf(d["location"]),
	}
	if p, ok := d["price"].(map[string]any); ok {
		if amt, ok := p["amount"].(float64); ok {
			l.Price = &Price{Amount: amt, Currency: stringOf(p["currency_code"])}
		}
	}
	if ts, ok := d["timestamp"].(float64); ok && ts > 0 {
		l.Published = time.UnixMilli(int64(ts)).UTC().Format(time.RFC3339)
	}
	if labels, ok := d["labels"].([]any); ok {
		for _, lb := range labels {
			if m, ok := lb.(map[string]any); ok && stringOf(m["text"]) != "" {
				l.Labels = append(l.Labels, stringOf(m["text"]))
			}
		}
	}
	if img, ok := d["image"].(map[string]any); ok {
		l.Image = stringOf(img["url"])
	}
	if dist, ok := d["distance"].(float64); ok && dist > 0 {
		setAttr(&l, "distance_m", dist)
	}

	for k, v := range d {
		if docHandled[k] {
			continue
		}
		switch v := v.(type) {
		case string:
			if v != "" {
				setAttr(&l, k, v)
			}
		case float64, bool:
			setAttr(&l, k, v)
		case map[string]any:
			// e.g. registration_class: {"id": 1, "value": "Personbil"}
			if s := stringOf(v["value"]); s != "" {
				setAttr(&l, k, s)
			}
		case []any:
			if len(v) > 0 && slices.IndexFunc(v, func(e any) bool { _, ok := e.(string); return !ok }) < 0 {
				setAttr(&l, k, v)
			}
		}
	}
	return l
}

func setAttr(l *Listing, k string, v any) {
	if l.Attributes == nil {
		l.Attributes = map[string]any{}
	}
	l.Attributes[k] = v
}

func stringOf(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case json.Number:
		return v.String()
	}
	return ""
}
