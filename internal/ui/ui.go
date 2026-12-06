// Package ui містить зібраний веб-інтерфейс (web/dist копіюється в internal/ui/dist).
package ui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS повертає кореневу файлову систему інтерфейсу.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
