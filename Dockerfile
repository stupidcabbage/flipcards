FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -o /flipcards ./cmd/flipcards

FROM alpine:3.23
RUN apk add --no-cache ca-certificates
COPY --from=build /flipcards /usr/local/bin/flipcards
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/flipcards"]
