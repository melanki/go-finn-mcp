package finn

import (
	"context"
	"fmt"
	"strings"
)

// FilterValue is one selectable value of a filter.
type FilterValue struct {
	Label    string        `json:"label"`
	Value    string        `json:"value"`
	Param    string        `json:"param,omitempty" jsonschema:"query parameter to use when it differs from the filter's"`
	Hits     int           `json:"hits"`
	Selected bool          `json:"selected,omitempty"`
	Children []FilterValue `json:"children,omitempty"`
}

// Filter describes one search filter and how to use it in a search.
type Filter struct {
	Param      string        `json:"param,omitempty" jsonschema:"query parameter for value filters"`
	Title      string        `json:"title"`
	Kind       string        `json:"kind" jsonschema:"values or range"`
	ParamFrom  string        `json:"param_from,omitempty"`
	ParamTo    string        `json:"param_to,omitempty"`
	Min        *float64      `json:"min,omitempty"`
	Max        *float64      `json:"max,omitempty"`
	Unit       string        `json:"unit,omitempty"`
	Values     []FilterValue `json:"values,omitempty"`
	MoreValues int           `json:"more_values,omitempty" jsonschema:"values left out; ask for this filter by name to see them all"`
}

// SortOption is a valid value for a search's sort parameter.
type SortOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// FiltersResult lists the filters and sort orders available for a search.
type FiltersResult struct {
	Market       string       `json:"market"`
	TotalMatches int          `json:"total_matches"`
	Sorts        []SortOption `json:"sorts,omitempty"`
	Filters      []Filter     `json:"filters"`
}

// Summaries show this many top-level values per filter; asking for one filter shows everything.
const summaryValueLimit = 25

// Filters returns the filters FINN offers for a search. With only set, it returns that filter alone,
// with its full (nested) value tree; otherwise each filter's top-level values are summarised.
func (c *Client) Filters(ctx context.Context, req SearchRequest, only string) (*FiltersResult, error) {
	req.Page = 0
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

	res := &FiltersResult{Market: req.Market, TotalMatches: ps.search.Metadata.ResultSize.MatchCount}
	for _, s := range ps.sorts {
		res.Sorts = append(res.Sorts, SortOption{Value: s.Sort, Label: s.Description})
	}

	var names []string
	for _, rf := range ps.search.Filters {
		if strings.HasPrefix(rf.Type, "MAP_") || rf.Type == "QUERY_FILTER" {
			continue
		}
		names = append(names, rf.Name)
		if only != "" && rf.Name != only {
			continue
		}
		res.Filters = append(res.Filters, convertFilter(rf, only != ""))
	}
	if only != "" && len(res.Filters) == 0 {
		return nil, fmt.Errorf("no filter named %q in market %s (available: %s)", only, req.Market, strings.Join(names, ", "))
	}
	return res, nil
}

func convertFilter(rf rawFilter, full bool) Filter {
	f := Filter{Title: rf.DisplayName}
	if rf.Type == "RANGE_FILTER" {
		f.Kind = "range"
		f.ParamFrom, f.ParamTo = rf.NameFrom, rf.NameTo
		f.Min, f.Max, f.Unit = rf.MinValue, rf.MaxValue, rf.Unit
		return f
	}
	f.Kind = "values"
	f.Param = rf.Name

	values := convertValues(rf.Name, rf.Items, full)
	if !full && len(values) > summaryValueLimit {
		f.MoreValues = len(values) - summaryValueLimit
		values = values[:summaryValueLimit]
	}
	f.Values = values
	return f
}

// convertValues drops values with no hits when any sibling has hits, since FINN lists
// every possible value (e.g. all car makes) even when a query rules most of them out.
func convertValues(param string, items []rawFilterItem, full bool) []FilterValue {
	anyHits := false
	for _, it := range items {
		if it.Hits > 0 {
			anyHits = true
			break
		}
	}
	var out []FilterValue
	for _, it := range items {
		if anyHits && it.Hits == 0 && !it.Selected {
			continue
		}
		v := FilterValue{Label: it.DisplayName, Value: it.Value, Hits: it.Hits, Selected: it.Selected}
		if it.Name != "" && it.Name != param {
			v.Param = it.Name
		}
		if full {
			v.Children = convertValues(param, it.Items, true)
		}
		out = append(out, v)
	}
	return out
}
