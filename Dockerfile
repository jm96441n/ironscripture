## DEV BUILD
FROM golang:1.24.2-bookworm AS dev-base
RUN apt-get update && apt-get install -y git && \
  go install github.com/air-verse/air@latest && go install github.com/jm96441n/assetid@latest

FROM dev-base AS dev-code
WORKDIR /go/src/app
COPY ./go.mod ./go.sum ./
RUN go mod download

FROM dev-code AS dev
WORKDIR /go/src/app
CMD ["air"]

## PROD BUILD
FROM golang:1.24.2-bookworm AS builder
WORKDIR /go/src/app
COPY . ./
RUN go mod download && make build-assets && CGO_ENABLED=0 go build -o /go/bin/app ./

FROM gcr.io/distroless/static-debian12:nonroot AS prod
COPY --from=builder /go/bin/app /app
CMD ["/app"]
