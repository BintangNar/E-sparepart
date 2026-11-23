package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"sparepart-mgmt/internal/qrlabel"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ---- Change these to control what gets generated ----
const (
	genNumber = 0 // how many spareparts to generate labels for; 0 = all
	labelType = 0 // 0 = small label, 1 = big label
)

func main() {
	connStr := os.Getenv("DATABASE_URL")
	if connStr == "" {
		// Default for local development
		connStr = "postgres://postgres:postgres@localhost:5432/E_sparepart"
	}

	defaultDir := "qrcode/label_small"
	if labelType == 1 {
		defaultDir = "qrcode/label_big"
	}

	outputDir := os.Getenv("LABEL_OUTPUT_DIR")
	if outputDir == "" {
		outputDir = defaultDir
	}

	if err := os.MkdirAll(outputDir, 0755); err != nil {
		log.Fatalf("failed to create output directory: %v", err)
	}

	pool, err := pgxpool.New(context.Background(), connStr)
	if err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}
	defer pool.Close()

	query := `SELECT kode_oracle, COALESCE(nama_item, ''), COALESCE(deskripsi, ''),
	                 COALESCE(jenis_mesin, ''), COALESCE(lokasi, '')
	          FROM spareparts WHERE deleted_at IS NULL`
	if genNumber > 0 {
		query += fmt.Sprintf(" LIMIT %d", genNumber)
	}

	rows, err := pool.Query(context.Background(), query)
	if err != nil {
		log.Fatalf("failed to query spareparts: %v", err)
	}
	defer rows.Close()

	var generated, skipped, failed int

	for rows.Next() {
		var kodeOracle, namaItem, deskripsi, jenisMesin, lokasi string
		if err := rows.Scan(&kodeOracle, &namaItem, &deskripsi, &jenisMesin, &lokasi); err != nil {
			log.Printf("failed to scan row: %v", err)
			failed++
			continue
		}

		var labelPNG []byte
		var outputPath string

		if labelType == 0 {
			outputPath = filepath.Join(outputDir, kodeOracle+".png")
			if _, err := os.Stat(outputPath); err == nil {
				skipped++
				continue
			}
			labelPNG, err = qrlabel.GenerateLabel(kodeOracle, deskripsi, lokasi)
		} else {
			outputPath = filepath.Join(outputDir, kodeOracle+"_big.png")
			if _, err := os.Stat(outputPath); err == nil {
				skipped++
				continue
			}
			labelPNG, err = qrlabel.GenerateDetailLabel(kodeOracle, namaItem, deskripsi, jenisMesin, lokasi)
		}

		if err != nil {
			log.Printf("failed to generate label for %s: %v", kodeOracle, err)
			failed++
			continue
		}

		if err := os.WriteFile(outputPath, labelPNG, 0644); err != nil {
			log.Printf("failed to save label for %s: %v", kodeOracle, err)
			failed++
			continue
		}

		generated++
	}

	if err := rows.Err(); err != nil {
		log.Fatalf("error iterating rows: %v", err)
	}

	fmt.Printf("\nLabel generation complete.\nGenerated: %d\nSkipped (already existed): %d\nFailed: %d\n", generated, skipped, failed)
}
