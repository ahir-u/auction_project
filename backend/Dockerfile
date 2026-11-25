FROM golang:1.27.4-trixie

WORKDIR /app
COPY go.mod go.sum *.go ./
COPY internal/ ./internal/
RUN go build -o /usr/local/bin/auction-backend .

CMD ["/usr/local/bin/auction-backend"]
