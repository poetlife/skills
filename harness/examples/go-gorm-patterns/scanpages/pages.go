// Package scanpages provides a reusable generic keyset pagination helper for GORM.
package scanpages

import (
	"errors"

	"gorm.io/gorm"
)

// DefaultPageSize is used when pageSize <= 0.
const DefaultPageSize = 500

// ScanPages reads all rows matching base in bounded ascending keyset pages.
//
// base carries the table/model, base WHERE predicates, and optional row lock.
// order must match the cursor predicate applied by after. Each page derives
// from a clean Session so the previous page's cursor WHERE never accumulates.
func ScanPages[T any](base *gorm.DB, order string, pageSize int, after func(*gorm.DB, T) *gorm.DB) ([]T, error) {
	if base == nil {
		return nil, errors.New("scanpages.ScanPages: nil gorm db")
	}
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	root := base.Order(order).Session(&gorm.Session{})
	var all []T
	for {
		q := root
		if len(all) > 0 && after != nil {
			q = after(root, all[len(all)-1])
		}
		var page []T
		if err := q.Limit(pageSize).Find(&page).Error; err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(page) < pageSize {
			return all, nil
		}
	}
}
