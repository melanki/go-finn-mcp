FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X github.com/melanki/go-finn-mcp/internal/server.Version=${VERSION}" -o /go-finn-mcp .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /go-finn-mcp /go-finn-mcp
EXPOSE 8080
ENTRYPOINT ["/go-finn-mcp", "-http", ":8080"]
