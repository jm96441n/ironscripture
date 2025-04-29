## DEV BUILD
FROM golang:1.24.2-bookworm AS dev-base
RUN go install github.com/air-verse/air@latest

FROM dev-base AS dev-code
COPY ./go.mod ./go.sum /
RUN go mod download

FROM dev-code AS dev
CMD ["air"]

## PROD BUILD
FROM golang:1.24.2-bookworm AS builder
WORKDIR /go/src/app
COPY . ./
RUN go mod download && make build-assets && CGO_ENABLED=0 go build -o /go/bin/app ./

FROM gcr.io/distroless/static-debian12:nonroot AS prod
COPY --from=builder /go/bin/app /app
CMD ["/app"]
