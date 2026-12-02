FROM golang:1.27.3 AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /mock-idp .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /mock-idp /mock-idp
EXPOSE 9400
ENTRYPOINT ["/mock-idp"]
