package storage

import "context"

// Store persists tenant media files (WebP/PNG/JPG) outside PostgreSQL.
type Store interface {
	Put(ctx context.Context, tenantID, filename, contentType string, data []byte) (key string, err error)
	PublicURL(key string) string
}
