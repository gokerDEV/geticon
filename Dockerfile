FROM golang:1.24-alpine AS builder
WORKDIR /src
COPY go.mod ./
COPY *.go ./
COPY cmd ./cmd
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/geticon ./cmd/geticon

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/geticon /geticon
EXPOSE 8080
ENTRYPOINT ["/geticon", "serve", "--addr", ":8080"]
