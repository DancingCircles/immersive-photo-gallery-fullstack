// Package migrations exposes versioned database migration files to the service.
package migrations

import "embed"

// Files contains every SQL migration compiled into the API and worker binaries.
//
//go:embed *.sql
var Files embed.FS
