package repository

import (
	"encoding/base64"
	"fmt"
	"strconv"
)

type Cursor struct {
	ID        int64
	CreatedAt int64
}

func EncodeCursor(c Cursor) string {
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d:%d", c.ID, c.CreatedAt)))
}
func DecodeCursor(value string) (Cursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return Cursor{}, err
	}
	var c Cursor
	var ts string
	if _, err := fmt.Sscanf(string(raw), "%d:%s", &c.ID, &ts); err != nil {
		return Cursor{}, err
	}
	c.CreatedAt, err = strconv.ParseInt(ts, 10, 64)
	return c, err
}
func ValidCursor(c Cursor) bool { return c.ID > 0 && c.CreatedAt > 0 }
