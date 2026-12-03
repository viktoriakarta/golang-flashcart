FROM golang:1.23-bookworm AS build
WORKDIR /src
COPY . .
RUN go mod tidy && CGO_ENABLED=0 go build -trimpath -o /flashcart ./cmd/flashcart
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /flashcart /flashcart
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/flashcart"]
