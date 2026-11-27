# go-finn-mcp

An [MCP](https://modelcontextprotocol.io) server for searching [FINN.no](https://www.finn.no), Norway's largest marketplace, written in Go.

It's a single static binary with no runtime dependencies, and it only makes read-only GET requests to `www.finn.no`.

> Unofficial. Not affiliated with or endorsed by FINN.no. It reads FINN's public web pages, so it can break when FINN changes them. Keep usage light and personal, and respect FINN's terms of use.

## Tools

| Tool | What it does |
|---|---|
| `finn_search` | Search one market and return a page of listings (price, location, publish time, and market-specific fields such as year, mileage and make). |
| `finn_filters` | List the filters and sort orders available for a market, with FINN's value codes and hit counts for the current query. Pass `filter` to see every value of one filter, including nested ones such as make → model. |
| `finn_listing` | Full details of any listing by FINN-kode: description, specifications, equipment, location, dealer, images, and for holiday homes facilities, house rules and bookings. |
| `finn_holiday_destinations` | Suggest holiday rental destinations for a place name. |
| `finn_holiday_search` | List holiday homes and cabins for rent at a destination, with optional minimum beds or bedrooms. |

Markets for `finn_search` and `finn_filters`:

| Market | Covers |
|---|---|
| `torget` | Torget: secondhand and new goods |
| `car` | Cars |
| `mc` | Motorcycles, mopeds, ATVs, snowmobiles |
| `caravan` | Caravans and motorhomes |
| `boat` | Boats |
| `construction` | Construction machinery |
| `truck`, `bus` | Trucks, buses |
| `tractor`, `combine`, `agri_tools` | Agricultural tractors, combine harvesters, implements |

Real estate and jobs are not supported.

### Filters

Filters are passed as a map from FINN's query parameter to a list of values, exactly as FINN uses them in its own search URLs. Ask `finn_filters` for the codes instead of guessing:

```json
{
  "market": "torget",
  "query": "racersykkel",
  "filters": {
    "location": ["0.20061"],
    "condition": ["2", "3"],
    "price_to": ["15000"]
  },
  "sort": "PUBLISHED_DESC"
}
```

Range filters use `<name>_from` / `<name>_to` (e.g. `year_from`, `mileage_to`). On Torget you can also search around a point with `lat`, `lon` and `radius` (metres).

## Install

With Go 1.26 or newer:

```bash
go install github.com/melanki/go-finn-mcp@latest
```

Or build from a checkout:

```bash
go build -o go-finn-mcp .
```

## Use with Claude Code

```bash
claude mcp add finn -- go-finn-mcp
```

Or in `.mcp.json`:

```json
{
  "mcpServers": {
    "finn": { "type": "stdio", "command": "go-finn-mcp" }
  }
}
```

## Use with Claude Desktop

Add to `claude_desktop_config.json`, using the full path to the binary:

```json
{
  "mcpServers": {
    "finn": { "command": "/home/you/go/bin/go-finn-mcp" }
  }
}
```

## HTTP mode

To run it as a shared service (for example in a container), serve MCP's streamable HTTP transport instead of stdio:

```bash
go-finn-mcp -http :8080
```

The MCP endpoint is `/mcp` and `/healthz` returns `ok`. There is no authentication, so keep it on a private network.

A prebuilt image is published to GitHub Container Registry:

```bash
docker run --rm -p 8080:8080 ghcr.io/melanki/go-finn-mcp:0.1.0
```

Register the HTTP endpoint with Claude Code:

```bash
claude mcp add --transport http finn http://<host>:8080/mcp
```

## A note on untrusted content

Listing titles and descriptions are written by whoever posted the ad. They are returned to the model as data, and the tool descriptions say so, but be careful about running this server in the same session as tools that can send messages, spend money or change things.

## Development

```bash
go test ./...
go vet ./...
```

Tests use small synthetic pages, so they don't touch the network. To check against the live site, run the binary and call the tools from an MCP client.

## License

[MIT](LICENSE)
