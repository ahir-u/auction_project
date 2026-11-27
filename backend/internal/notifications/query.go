package notifications

import (
	"encoding/base64"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/httpapi"
)

type listQuery struct {
	limit  int
	unread bool
	before *cursor
}

type cursor struct {
	createdAt time.Time
	id        int64
}

func (c cursor) encode() string {
	return base64.RawURLEncoding.EncodeToString([]byte(c.createdAt.UTC().Format(time.RFC3339Nano) + "|" + httpapi.IDString(c.id)))
}

func decodeCursor(value string) (cursor, bool) {
	if len(value) > 80 {
		return cursor{}, false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return cursor{}, false
	}
	date, id, found := strings.Cut(string(decoded), "|")
	createdAt, err := time.Parse(time.RFC3339Nano, date)
	notificationID, validID := httpapi.ParseID(id)
	result := cursor{createdAt: createdAt, id: notificationID}
	return result, found && err == nil && validID && result.encode() == value
}

func parseListQuery(raw string) (listQuery, error) {
	query := listQuery{limit: 20}
	badQuery := httpapi.Invalid("Supply a limit from 1 to 50, an optional cursor, and unread=true or unread=false.")
	values, err := url.ParseQuery(raw)
	if err != nil {
		return query, badQuery
	}
	for key, items := range values {
		if len(items) != 1 {
			return query, badQuery
		}
		value := items[0]
		switch key {
		case "limit":
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 || n > 50 || strconv.Itoa(n) != value {
				return query, badQuery
			}
			query.limit = n
		case "unread":
			if value != "true" && value != "false" {
				return query, badQuery
			}
			query.unread = value == "true"
		case "cursor":
			before, ok := decodeCursor(value)
			if !ok {
				return query, badQuery
			}
			query.before = &before
		default:
			return query, badQuery
		}
	}
	return query, nil
}
