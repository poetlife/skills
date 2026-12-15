package scanpages_test

import (
	"fmt"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"example.com/go-gorm-patterns/scanpages"
)

type ledgerRow struct {
	ID     string `gorm:"primaryKey"`
	Realm  string `gorm:"index"`
	Amount int64
}

func TestScanPagesReadsAllPagesWithoutWhereLeakage(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{SkipDefaultTransaction: true})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&ledgerRow{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	for i := 1; i <= 7; i++ {
		if err := db.Create(&ledgerRow{
			ID:     fmt.Sprintf("row-%02d", i),
			Realm:  "r1",
			Amount: int64(i * 10),
		}).Error; err != nil {
			t.Fatalf("seed row %d: %v", i, err)
		}
	}
	// Seed a row from another realm to verify base WHERE is preserved across pages.
	if err := db.Create(&ledgerRow{ID: "row-99", Realm: "r2", Amount: 999}).Error; err != nil {
		t.Fatalf("seed r2: %v", err)
	}

	base := db.Model(&ledgerRow{}).Where("realm = ?", "r1")
	rows, err := scanpages.ScanPages[ledgerRow](base, "id ASC", 3, func(q *gorm.DB, last ledgerRow) *gorm.DB {
		return q.Where("id > ?", last.ID)
	})
	if err != nil {
		t.Fatalf("ScanPages: %v", err)
	}
	if len(rows) != 7 {
		t.Fatalf("expected 7 rows in realm r1, got %d", len(rows))
	}
	for i, r := range rows {
		want := fmt.Sprintf("row-%02d", i+1)
		if r.ID != want {
			t.Fatalf("row[%d] = %q, want %q", i, r.ID, want)
		}
	}
}
