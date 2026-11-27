package finn

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// searchPage wraps state the way FINN's search pages do: base64 JSON in a <script>.
func searchPage(t *testing.T, search, sorts any) string {
	t.Helper()
	blob, err := json.Marshal(map[string]any{
		"queries": []any{
			map[string]any{"queryKey": []any{"navigation-categories"}, "state": map[string]any{"data": []any{}}},
			map[string]any{"queryKey": []any{map[string]any{"scope": "sort"}}, "state": map[string]any{"data": sorts}},
			map[string]any{"queryKey": []any{map[string]any{"scope": "search"}}, "state": map[string]any{"data": search}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return `<html><body><script>window.x=1</script><script type="application/json">` +
		base64.StdEncoding.EncodeToString(blob) + `</script></body></html>`
}

var testSearch = map[string]any{
	"docs": []any{
		map[string]any{
			"id": "123456", "heading": "Tesla Model Y", "canonical_url": "https://www.finn.no/mobility/item/123456",
			"location": "Dal", "timestamp": 1795734929000.0, "price": map[string]any{"amount": 335000, "currency_code": "NOK"},
			"image": map[string]any{"url": "https://images.example/1"}, "labels": []any{map[string]any{"text": "Privat"}},
			"year": 2024, "fuel": "El", "registration_class": map[string]any{"id": 1, "value": "Personbil"},
			"image_urls": []any{"a", "b"}, "coordinates": map[string]any{"lat": 1}, "service_documents": []any{},
		},
	},
	"filters": []any{
		map[string]any{"name": "q", "type": "QUERY_FILTER"},
		map[string]any{"name": "bbox", "type": "MAP_BBOX_FILTER"},
		map[string]any{"name": "price", "display_name": "Pris", "type": "RANGE_FILTER", "min_value": 0, "max_value": 700000,
			"unit": "kr", "name_from": "price_from", "name_to": "price_to"},
		map[string]any{"name": "variant", "display_name": "Merke og Modell", "type": "STANDARD_FILTER", "filter_items": []any{
			map[string]any{"display_name": "Abarth", "name": "variant", "value": "0.8093", "hits": 0},
			map[string]any{"display_name": "Tesla", "name": "variant", "value": "0.8078", "hits": 10, "filter_items": []any{
				map[string]any{"display_name": "Model Y", "name": "variant", "value": "1.8078.1", "hits": 7},
			}},
		}},
	},
	"metadata": map[string]any{
		"result_size": map[string]any{"match_count": 2183},
		"paging":      map[string]any{"current": 1, "last": 45},
		"sort":        "RELEVANCE",
	},
}

// testClient serves routes by path; a body of the form "-> /path" is a 301 redirect to that path.
func testClient(t *testing.T, routes map[string]string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := routes[r.URL.Path]
		switch {
		case !ok:
			http.NotFound(w, r)
		case strings.HasPrefix(body, "-> "):
			http.Redirect(w, r, strings.TrimPrefix(body, "-> "), http.StatusMovedPermanently)
		default:
			_, _ = w.Write([]byte(body))
		}
	}))
	t.Cleanup(srv.Close)
	c := NewClient()
	c.BaseURL = srv.URL
	return c
}

func TestSearch(t *testing.T) {
	c := testClient(t, map[string]string{"/mobility/search/car": searchPage(t, testSearch, nil)})
	res, err := c.Search(context.Background(), SearchRequest{
		Market: "car", Query: "tesla", Sort: "PRICE_ASC", Page: 2,
		Filters: map[string][]string{"fuel": {"4"}, "empty": {""}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.SearchURL, "/mobility/search/car?") || !strings.Contains(res.SearchURL, "fuel=4") ||
		!strings.Contains(res.SearchURL, "page=2") || strings.Contains(res.SearchURL, "empty") {
		t.Errorf("unexpected search URL %s", res.SearchURL)
	}
	if res.TotalMatches != 2183 || res.TotalPages != 45 || len(res.Listings) != 1 {
		t.Fatalf("unexpected result %+v", res)
	}
	l := res.Listings[0]
	if l.FinnCode != "123456" || l.Price.Amount != 335000 || l.Published != "2026-11-26T23:15:29Z" || l.Labels[0] != "Privat" {
		t.Errorf("unexpected listing %+v", l)
	}
	want := map[string]any{"year": 2024.0, "fuel": "El", "registration_class": "Personbil"}
	if !reflect.DeepEqual(l.Attributes, want) {
		t.Errorf("attributes = %v, want %v", l.Attributes, want)
	}
}

func TestSearchUnknownMarket(t *testing.T) {
	_, err := NewClient().Search(context.Background(), SearchRequest{Market: "house"})
	if err == nil || !strings.Contains(err.Error(), "torget") {
		t.Fatalf("expected unknown-market error listing valid markets, got %v", err)
	}
}

func TestSearchPageWithoutState(t *testing.T) {
	c := testClient(t, map[string]string{"/recommerce/forsale/search": "<html><script>eyJub3BlIjoxfQ==</script></html>"})
	if _, err := c.Search(context.Background(), SearchRequest{Market: "torget"}); err == nil {
		t.Fatal("expected error for page without search state")
	}
}

func TestFilters(t *testing.T) {
	sorts := []any{map[string]any{"sort": "PRICE_ASC", "description": "Pris lav-høy"}}
	c := testClient(t, map[string]string{"/mobility/search/car": searchPage(t, testSearch, sorts)})

	res, err := c.Filters(context.Background(), SearchRequest{Market: "car"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Filters) != 2 {
		t.Fatalf("expected map and query filters to be hidden, got %+v", res.Filters)
	}
	if r := res.Filters[0]; r.Kind != "range" || r.ParamFrom != "price_from" || *r.Max != 700000 {
		t.Errorf("unexpected range filter %+v", r)
	}
	v := res.Filters[1]
	if len(v.Values) != 1 || v.Values[0].Label != "Tesla" || v.Values[0].Children != nil {
		t.Errorf("summary should drop zero-hit values and children: %+v", v.Values)
	}
	if len(res.Sorts) != 1 || res.Sorts[0].Value != "PRICE_ASC" {
		t.Errorf("unexpected sorts %+v", res.Sorts)
	}

	one, err := c.Filters(context.Background(), SearchRequest{Market: "car"}, "variant")
	if err != nil {
		t.Fatal(err)
	}
	if got := one.Filters[0].Values[0].Children; len(got) != 1 || got[0].Value != "1.8078.1" {
		t.Errorf("single-filter view should include children, got %+v", got)
	}

	if _, err := c.Filters(context.Background(), SearchRequest{Market: "car"}, "nope"); err == nil ||
		!strings.Contains(err.Error(), "variant") {
		t.Errorf("expected error listing available filters, got %v", err)
	}
}

func TestTorgetListing(t *testing.T) {
	state := map[string]any{"loaderData": map[string]any{
		"root": map[string]any{},
		"item-recommerce": map[string]any{"itemData": map[string]any{
			"title": "Barnesykkel", "description": "Pent  brukt\n\n\n\nhenting", "price": 90,
			"adViewTypeLabel": "Til salgs", "disposed": true,
			"category": map[string]any{"value": "Barnesykkel", "parent": map[string]any{"value": "Sykkelsport"}},
			"extras":   []any{map[string]any{"label": "Tilstand", "value": "Pent brukt"}},
			"images":   []any{map[string]any{"uri": "https://images.example/1"}},
			"location": map[string]any{"postalCode": "1337", "postalName": "Sandvika"},
			"meta":     map[string]any{"edited": "2026-11-26T22:36:58+01:00"},
		}},
	}}
	inner, _ := json.Marshal(state)
	quoted, _ := json.Marshal(string(inner))
	page := `<script>window.__staticRouterHydrationData = JSON.parse(` + string(quoted) + `);</script>`

	c := testClient(t, map[string]string{
		"/1234567":                         "-> /recommerce/forsale/item/1234567",
		"/recommerce/forsale/item/1234567": page,
	})

	d, err := c.Listing(context.Background(), "1234567")
	if err != nil {
		t.Fatal(err)
	}
	if d.Kind != "torget" || d.Title != "Barnesykkel" || d.Price.Amount != 90 || d.Status != "Solgt" ||
		d.Category != "Sykkelsport > Barnesykkel" || d.Location != "1337 Sandvika" || d.ImageCount != 1 {
		t.Errorf("unexpected details %+v", d)
	}
	if d.Description != "Pent brukt\n\nhenting" {
		t.Errorf("description = %q", d.Description)
	}
	if !strings.HasSuffix(d.URL, "/recommerce/forsale/item/1234567") {
		t.Errorf("URL should be the final redirected URL, got %s", d.URL)
	}
}

func TestMobilityListing(t *testing.T) {
	page := `<html><head><script type="application/ld+json">{"@type":"BreadcrumbList"}</script>
<script type="application/ld+json">{"@type":"Product","name":"Tesla Model Y","offers":{"price":335000,"priceCurrency":"NOK"},
"image":[{"@type":"ImageObject","contentUrl":"https://images.example/1"},{"@type":"ImageObject","contentUrl":"https://images.example/2"}]}</script></head>
<body>
<section><h2>Beskrivelse</h2><div><div><strong>Pent!<br><br></strong>Linje to&nbsp;her<br>Linje tre</div></div></section>
<section><h2>Spesifikasjoner</h2><dl>
  <div><dt>Merke</dt><dd>Tesla</dd></div>
  <div><dt>Årsavgift</dt><dd><a href="https://example">Les mer</a></dd></div>
  <div><dt>Rekkevidde <span>(WLTP)<w-attention><p slot="message">WLTP er et måltall</p></w-attention></span></dt><dd>455&nbsp;km</dd></div>
</dl></section>
<section><h2>Utstyr</h2><ul><li>ABS-bremser</li><li>Isofix</li></ul></section>
<script id="advertising-initial-state" type="application/json">{"config":{"adServer":{"gam":{"targeting":[
  {"key":"id","value":["123456"]},{"key":"images","value":["item/123456/a","item/123456/b","item/123456/c"]}]}}}}</script>
<div><h2>Selgerens infokort</h2><img><h3>Bilhuset AS</h3></div>
<div><h2>Sted</h2><div><span>Vognvegen 22, 2072 Dal</span></div></div>
<div><h2>Annonseinformasjon</h2><div><div><p>FINN-kode</p><p>123456</p></div><div><p>Sist oppdatert</p><p>27. november 2026, 00:34</p></div></div></div>
</body></html>`
	c := testClient(t, map[string]string{"/123456": "-> /mobility/item/123456", "/mobility/item/123456": page})

	d, err := c.Listing(context.Background(), "123456")
	if err != nil {
		t.Fatal(err)
	}
	wantSpecs := []Spec{{"Merke", "Tesla"}, {"Rekkevidde (WLTP)", "455 km"}}
	if !reflect.DeepEqual(d.Specs, wantSpecs) {
		t.Errorf("specs = %+v", d.Specs)
	}
	if d.Description != "Pent!\n\nLinje to her\nLinje tre" {
		t.Errorf("description = %q", d.Description)
	}
	if d.Kind != "mobility" || d.Price.Amount != 335000 || d.Seller != "Bilhuset AS" || d.Location != "Vognvegen 22, 2072 Dal" ||
		d.Updated != "27. november 2026, 00:34" || len(d.Equipment) != 2 || d.ImageCount != 3 ||
		d.Images[0] != "https://images.finncdn.no/dynamic/default/item/123456/a" {
		t.Errorf("unexpected details %+v", d)
	}
}

func TestListingRejectsBadCode(t *testing.T) {
	for _, code := range []string{"", "12", "abc12345", "123456/../x"} {
		if _, err := NewClient().Listing(context.Background(), code); err == nil {
			t.Errorf("expected error for %q", code)
		}
	}
}

func TestListingNotFound(t *testing.T) {
	c := testClient(t, nil)
	if _, err := c.Listing(context.Background(), "99999999"); err == nil || !strings.Contains(err.Error(), "removed") {
		t.Fatalf("expected not-found error, got %v", err)
	}
}

func TestHolidayListing(t *testing.T) {
	next := map[string]any{"props": map[string]any{"pageProps": map[string]any{"swrFallback": map[string]any{
		"objectDataKey": map[string]any{
			"heading": "Hytte i Trysil", "description": "Fin hytte", "residenceDescription": "Fin hytte",
			"areaDescription": "Nær bakken<br>\nSki inn/ut", "propertyType": "Hytte", "noOfBeds": "8",
			"facilities": []any{"Badstue"}, "bookingEnabled": true,
			"bookings": []any{
				map[string]any{"startDate": "2020-01-01T00:00:00", "endDate": "2020-01-05T00:00:00"},
				map[string]any{"startDate": "2099-12-30T00:00:00", "endDate": "2100-01-03T00:00:00"},
			}, "status": map[string]any{"isActive": true},
			"location": map[string]any{"address": "Trysil, Norge"},
			"images":   []any{map[string]any{"src": "https://images.example/big", "thumbSrc": "https://images.example/t"}},
		},
		"AVAILABILITY_INFO_42":         map[string]any{"minRentalDuration": 4, "maxRentalDuration": 24},
		"currentCancellationPolicyKey": map[string]any{"displayName": "Moderat"},
	}}}}
	b, _ := json.Marshal(next)
	page := `<html><script id="__NEXT_DATA__" type="application/json">` + string(b) + `</script></html>`

	d, err := parseHolidayListing([]byte(page))
	if err != nil {
		t.Fatal(err)
	}
	h := d.HolidayHome
	if d.Description != "Fin hytte\n\nNær bakken\nSki inn/ut" {
		t.Errorf("description = %q", d.Description)
	}
	if !reflect.DeepEqual(h.Booked, []Stay{{"2099-12-30", "2100-01-03"}}) {
		t.Errorf("booked = %v (past bookings should be dropped)", h.Booked)
	}
	if h.MinNights != 4 || h.Cancellation != "Moderat" || !h.OnlineBooking || d.Images[0] != "https://images.example/big" {
		t.Errorf("unexpected holiday home %+v / %+v", d, h)
	}
}

func TestHolidaySearch(t *testing.T) {
	list := `{"stats":{"numResults":499,"totalPages":17,"currentPage":1},"resultItems":[
		{"id":"42","heading":"Hytte","no_of_bedrooms":4,"sleeping_capacity":10,"price_min":1450,"bookings_enabled":true,
		 "locality":"Ljørdalen","municipality":"Trysil","county":"Innlandet","country":"Norge"}]}`
	c := testClient(t, map[string]string{
		"/travel-api/fhh/list":         list,
		"/travel-api/fhh/autocomplete": `[{"destination":"Trysil, Norge","numResults":499},{"destination":"","numResults":3}]`,
	})
	res, err := c.HolidaySearch(context.Background(), HolidaySearchRequest{Destination: "Trysil, Norge", MinBeds: 10})
	if err != nil {
		t.Fatal(err)
	}
	r := res.Rentals[0]
	if res.TotalMatches != 499 || r.Beds != 10 || *r.PriceFrom != 1450 || r.Place != "Ljørdalen, Trysil, Innlandet, Norge" ||
		!strings.HasSuffix(r.URL, "finnkode=42") {
		t.Errorf("unexpected result %+v", res)
	}
	dests, err := c.HolidayDestinations(context.Background(), "trysil")
	if err != nil {
		t.Fatal(err)
	}
	if len(dests) != 1 || dests[0].Listings != 499 {
		t.Errorf("unexpected destinations %+v", dests)
	}
}

func TestRedirectToOtherHostRefused(t *testing.T) {
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) }))
	defer evil.Close()
	srv := httptest.NewServer(http.RedirectHandler(evil.URL, http.StatusFound))
	defer srv.Close()
	c := NewClient()
	c.BaseURL = srv.URL
	// httptest servers share 127.0.0.1 but differ by port, so hosts differ.
	if _, _, err := c.get(context.Background(), "/"); err == nil || !strings.Contains(err.Error(), "refusing redirect") {
		t.Fatalf("expected refused redirect, got %v", err)
	}
}
