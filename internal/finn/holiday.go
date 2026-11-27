package finn

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

const holidayAPI = "/travel-api/fhh"

// Destination is a holiday rental destination suggestion.
type Destination struct {
	Destination string `json:"destination" jsonschema:"pass this to the holiday search"`
	Listings    int    `json:"listings"`
}

// HolidayDestinations suggests destinations matching a free-text query.
func (c *Client) HolidayDestinations(ctx context.Context, query string) ([]Destination, error) {
	body, _, err := c.get(ctx, holidayAPI+"/autocomplete?query="+url.QueryEscape(query))
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Destination string `json:"destination"`
		NumResults  int    `json:"numResults"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("decoding destinations: %w", err)
	}
	out := make([]Destination, 0, len(raw))
	for _, r := range raw {
		if r.Destination == "" {
			continue
		}
		out = append(out, Destination{Destination: r.Destination, Listings: r.NumResults})
	}
	return out, nil
}

// HolidaySearchRequest filters holiday rentals.
type HolidaySearchRequest struct {
	Destination string
	MinBeds     int
	MinBedrooms int
	Page        int
}

// HolidayRental is a compact holiday rental search hit.
type HolidayRental struct {
	FinnCode      string   `json:"finn_code"`
	Title         string   `json:"title"`
	URL           string   `json:"url"`
	Place         string   `json:"place"`
	Bedrooms      int      `json:"bedrooms"`
	Beds          int      `json:"beds"`
	PriceFrom     *float64 `json:"price_from,omitempty" jsonschema:"lowest listed price in NOK"`
	OnlineBooking bool     `json:"online_booking"`
	Image         string   `json:"image,omitempty"`
}

// HolidaySearchResult is one page of holiday rentals.
type HolidaySearchResult struct {
	TotalMatches int             `json:"total_matches"`
	Page         int             `json:"page"`
	TotalPages   int             `json:"total_pages"`
	Rentals      []HolidayRental `json:"rentals"`
}

// HolidaySearch lists holiday rentals at a destination.
func (c *Client) HolidaySearch(ctx context.Context, req HolidaySearchRequest) (*HolidaySearchResult, error) {
	v := url.Values{}
	if req.Destination != "" {
		v.Set("destination", req.Destination)
	}
	if req.MinBeds > 0 {
		v.Set("no_of_beds_from", strconv.Itoa(req.MinBeds))
	}
	if req.MinBedrooms > 0 {
		v.Set("no_of_bedrooms_from", strconv.Itoa(req.MinBedrooms))
	}
	if req.Page > 1 {
		v.Set("page", strconv.Itoa(req.Page))
	}
	body, _, err := c.get(ctx, holidayAPI+"/list?"+v.Encode())
	if err != nil {
		return nil, err
	}
	var raw struct {
		Stats struct {
			NumResults  int `json:"numResults"`
			TotalPages  int `json:"totalPages"`
			CurrentPage int `json:"currentPage"`
		} `json:"stats"`
		Items []struct {
			ID           string   `json:"id"`
			Heading      string   `json:"heading"`
			ImageURL     string   `json:"imageurl"`
			Bedrooms     int      `json:"no_of_bedrooms"`
			Capacity     int      `json:"sleeping_capacity"`
			PriceMin     *float64 `json:"price_min"`
			Bookable     bool     `json:"bookings_enabled"`
			Locality     string   `json:"locality"`
			Municipality string   `json:"municipality"`
			County       string   `json:"county"`
			Country      string   `json:"country"`
		} `json:"resultItems"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("decoding holiday search: %w", err)
	}
	res := &HolidaySearchResult{
		TotalMatches: raw.Stats.NumResults,
		Page:         raw.Stats.CurrentPage,
		TotalPages:   raw.Stats.TotalPages,
		Rentals:      make([]HolidayRental, 0, len(raw.Items)),
	}
	for _, it := range raw.Items {
		res.Rentals = append(res.Rentals, HolidayRental{
			FinnCode:      it.ID,
			Title:         it.Heading,
			URL:           c.BaseURL + "/reise/feriehus-hytteutleie/ad.html?finnkode=" + it.ID,
			Place:         joinNonEmpty(", ", it.Locality, it.Municipality, it.County, it.Country),
			Bedrooms:      it.Bedrooms,
			Beds:          it.Capacity,
			PriceFrom:     it.PriceMin,
			OnlineBooking: it.Bookable,
			Image:         it.ImageURL,
		})
	}
	return res, nil
}

// HolidayHome holds the rental-specific parts of a holiday home listing.
type HolidayHome struct {
	PropertyType  string         `json:"property_type,omitempty"`
	Size          string         `json:"size,omitempty"`
	Bedrooms      string         `json:"bedrooms,omitempty"`
	Beds          string         `json:"beds,omitempty"`
	Bathrooms     string         `json:"bathrooms,omitempty"`
	Facilities    []string       `json:"facilities,omitempty"`
	NearBy        []string       `json:"nearby,omitempty"`
	HouseRules    map[string]any `json:"house_rules,omitempty"`
	Pricing       map[string]any `json:"pricing,omitempty"`
	OnlineBooking bool           `json:"online_booking"`
	MinNights     int            `json:"min_nights,omitempty"`
	MaxNights     int            `json:"max_nights,omitempty"`
	Cancellation  string         `json:"cancellation_policy,omitempty"`
	Booked        []Stay         `json:"booked,omitempty" jsonschema:"existing bookings; the from date is the first booked night, to is the checkout day"`
}

// Stay is a booked period.
type Stay struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Holiday home pages are a Next.js app; listing data sits in __NEXT_DATA__ under pageProps.swrFallback.
func parseHolidayListing(body []byte) (*ListingDetails, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	var next struct {
		Props struct {
			PageProps struct {
				SWR map[string]json.RawMessage `json:"swrFallback"`
			} `json:"pageProps"`
		} `json:"props"`
	}
	if err := json.Unmarshal([]byte(doc.Find("script#__NEXT_DATA__").Text()), &next); err != nil {
		return nil, errors.New("holiday home data not found in page")
	}
	swr := next.Props.PageProps.SWR

	var obj struct {
		Heading        string         `json:"heading"`
		Description    string         `json:"description"`
		ResidenceDesc  string         `json:"residenceDescription"`
		AreaDesc       string         `json:"areaDescription"`
		RoomsDesc      string         `json:"roomsDescription"`
		EstateSize     string         `json:"estateSize"`
		PropertyType   string         `json:"propertyType"`
		Beds           string         `json:"noOfBeds"`
		Bedrooms       string         `json:"noOfBedrooms"`
		Bathrooms      string         `json:"noOfBathrooms"`
		Facilities     []string       `json:"facilities"`
		HouseRules     map[string]any `json:"houseRules"`
		PoiNearBy      []string       `json:"poiNearBy"`
		Pricing        map[string]any `json:"pricing"`
		BookingEnabled bool           `json:"bookingEnabled"`
		Modified       string         `json:"modified"`
		Bookings       []struct {
			Start string `json:"startDate"`
			End   string `json:"endDate"`
		} `json:"bookings"`
		Location struct {
			Address string `json:"address"`
		} `json:"location"`
		Status struct {
			IsActive bool `json:"isActive"`
		} `json:"status"`
		Images []struct {
			Src      string `json:"src"`
			ThumbSrc string `json:"thumbSrc"`
		} `json:"images"`
	}
	if err := json.Unmarshal(swr["objectDataKey"], &obj); err != nil || obj.Heading == "" {
		return nil, errors.New("holiday home data not found in page")
	}

	// Descriptions often repeat each other; keep distinct ones in reading order.
	var parts []string
	for _, s := range []string{obj.Description, obj.ResidenceDesc, obj.RoomsDesc, obj.AreaDesc} {
		t := htmlFragmentText(s)
		if t != "" && !containsString(parts, t) {
			parts = append(parts, t)
		}
	}

	h := &HolidayHome{
		PropertyType:  obj.PropertyType,
		Size:          obj.EstateSize,
		Bedrooms:      obj.Bedrooms,
		Beds:          obj.Beds,
		Bathrooms:     obj.Bathrooms,
		Facilities:    obj.Facilities,
		NearBy:        obj.PoiNearBy,
		HouseRules:    obj.HouseRules,
		Pricing:       obj.Pricing,
		OnlineBooking: obj.BookingEnabled,
	}

	var policy struct {
		DisplayName string `json:"displayName"`
	}
	if json.Unmarshal(swr["currentCancellationPolicyKey"], &policy) == nil {
		h.Cancellation = policy.DisplayName
	}
	for key, raw := range swr {
		if !strings.HasPrefix(key, "AVAILABILITY_INFO_") {
			continue
		}
		var info struct {
			Min int `json:"minRentalDuration"`
			Max int `json:"maxRentalDuration"`
		}
		if json.Unmarshal(raw, &info) == nil {
			h.MinNights, h.MaxNights = info.Min, info.Max
		}
	}
	// The per-day availability list on the page does not reflect bookings, so report those instead.
	today := time.Now().Format(time.DateOnly)
	for _, b := range obj.Bookings {
		from, to := datePart(b.Start), datePart(b.End)
		if to >= today {
			h.Booked = append(h.Booked, Stay{From: from, To: to})
		}
	}

	d := &ListingDetails{
		Kind:        "holiday_home",
		Title:       obj.Heading,
		Description: strings.Join(parts, "\n\n"),
		Location:    obj.Location.Address,
		Updated:     obj.Modified,
		HolidayHome: h,
	}
	if !obj.Status.IsActive {
		d.Status = "inactive"
	}
	for _, img := range obj.Images {
		if img.Src != "" {
			d.Images = append(d.Images, img.Src)
		} else if img.ThumbSrc != "" {
			d.Images = append(d.Images, img.ThumbSrc)
		}
	}
	return d, nil
}

func datePart(timestamp string) string {
	if len(timestamp) >= len(time.DateOnly) {
		return timestamp[:len(time.DateOnly)]
	}
	return timestamp
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" && !containsString(out, p) {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
