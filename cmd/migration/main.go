package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Aspect ratios (width/height): small 8.5x2.5cm = 3.4, large 10x6cm ≈ 1.67

func main() {
	dir := flag.String("dir", "", "folder containing {kode_oracle}.png files")
	format := flag.String("format", "", "label format: small or large")
	dryRun := flag.Bool("dry-run", false, "report only, write nothing")
	suffix := flag.String("suffix", "", "filename suffix to strip before the extension, e.g. _big")

	flag.Parse()
	if *dir == "" || (*format != "small" && *format != "large") {
		log.Fatal("-dir and -format (small|large) are required")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	files, err := filepath.Glob(filepath.Join(*dir, "*.png"))
	if err != nil {
		log.Fatal(err)
	}

	var inserted, existing, orphans, invalid int
	for _, path := range files {
		kode := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		kode = strings.TrimSuffix(kode, *suffix)

		data, err := os.ReadFile(path)
		if err != nil {
			log.Printf("READ ERROR %s: %v", path, err)
			invalid++
			continue
		}
		if _, err := png.DecodeConfig(bytes.NewReader(data)); err != nil {
			log.Printf("INVALID PNG %s: %v", path, err)
			invalid++
			continue
		}

		var exists bool
		if err := pool.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM spareparts WHERE kode_oracle = $1)`, kode,
		).Scan(&exists); err != nil {
			log.Fatal(err)
		}
		if !exists {
			log.Printf("ORPHAN %s (no matching sparepart)", kode)
			orphans++
			continue
		}
		if *dryRun {
			inserted++
			continue
		}

		tag, err := pool.Exec(ctx,
			`INSERT INTO qr_labels (kode_oracle, format, png)
			 VALUES ($1, $2, $3)
			 ON CONFLICT (kode_oracle, format) DO NOTHING`,
			kode, *format, data)
		if err != nil {
			log.Fatalf("insert %s: %v", kode, err)
		}
		if tag.RowsAffected() == 0 {
			existing++
		} else {
			inserted++
		}
	}

	fmt.Printf("files=%d inserted=%d already_in_db=%d orphans=%d invalid=%d dry_run=%v\n",
		len(files), inserted, existing, orphans, invalid, *dryRun)
}
