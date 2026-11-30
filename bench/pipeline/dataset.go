package main

import (
	"bufio"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/glebarez/go-sqlite"

	"github.com/longkeyy/go-datax/internal/connector"
)

// datasetSchema matches the 12-column deterministic dataset used by the DataX
// reference baseline so rows/s and RSS are directly comparable.
var datasetSchema = connector.Schema{
	{Name: "id", Type: connector.TypeInt64},
	{Name: "name", Type: connector.TypeString},
	{Name: "email", Type: connector.TypeString},
	{Name: "age", Type: connector.TypeInt64},
	{Name: "score", Type: connector.TypeFloat64},
	{Name: "status", Type: connector.TypeString},
	{Name: "city", Type: connector.TypeString},
	{Name: "payload", Type: connector.TypeString},
	{Name: "created_at", Type: connector.TypeTimestamp},
	{Name: "updated_at", Type: connector.TypeTimestamp},
	{Name: "flag", Type: connector.TypeInt64},
	{Name: "note", Type: connector.TypeString},
}

var benchStatuses = [4]string{"active", "inactive", "pending", "deleted"}

var benchCities = [8]string{"Beijing", "Shanghai", "Guangzhou", "Shenzhen", "Hangzhou", "Chengdu", "Wuhan", "Xian"}

const benchPayloadSuffix = "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"

const datasetVersion = 1

// ensureDataset writes rows-<n>.txt unless a matching version sidecar exists.
func ensureDataset(dir string, rows int, regenerate bool) (string, int64, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", 0, err
	}
	path := filepath.Join(dir, fmt.Sprintf("rows-%d.txt", rows))
	metaPath := path + ".meta"
	wantMeta := fmt.Sprintf("version=%d rows=%d", datasetVersion, rows)
	if !regenerate {
		if info, err := os.Stat(path); err == nil && info.Size() > 0 {
			if meta, metaErr := os.ReadFile(metaPath); metaErr == nil && strings.TrimSpace(string(meta)) == wantMeta {
				return path, info.Size(), nil
			}
		}
	}
	if err := generateDataset(path, rows); err != nil {
		return "", 0, err
	}
	if err := os.WriteFile(metaPath, []byte(wantMeta+"\n"), 0o644); err != nil {
		return "", 0, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", 0, err
	}
	return path, info.Size(), nil
}

func generateDataset(path string, rows int) error {
	if rows <= 0 {
		return fmt.Errorf("rows must be positive")
	}
	tempPath := path + ".tmp"
	file, err := os.Create(tempPath)
	if err != nil {
		return err
	}
	defer os.Remove(tempPath)
	defer file.Close()

	writer := bufio.NewWriterSize(file, 1<<20)
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 1; i <= rows; i++ {
		note := fmt.Sprintf("note-%d", i%1000)
		if i%7 == 0 {
			note = `\N`
		}
		_, err := fmt.Fprintf(writer,
			"%d,user_%08d,user%08d@example.com,%d,%d.%02d,%s,%s,payload-%010d-%s,%s,%s,%d,%s\n",
			i, i, i,
			18+i%60,
			(i%10000)/100, i%100,
			benchStatuses[i%4],
			benchCities[i%8],
			i, benchPayloadSuffix,
			base.Add(time.Duration(i%86400)*time.Second).Format("2006-01-02 15:04:05"),
			base.Add(time.Duration((i*7)%86400)*time.Second).Format("2006-01-02 15:04:05"),
			i%2,
			note,
		)
		if err != nil {
			return fmt.Errorf("write row %d: %w", i, err)
		}
	}
	if err := writer.Flush(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

// prepareSQLite creates a fresh database with the benchmark target table.
func prepareSQLite(path, table string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	_ = os.Remove(path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()
	statement := fmt.Sprintf(`CREATE TABLE %s (
		id INTEGER PRIMARY KEY,
		name TEXT,
		email TEXT,
		age INTEGER,
		score REAL,
		status TEXT,
		city TEXT,
		payload TEXT,
		created_at TIMESTAMP,
		updated_at TIMESTAMP,
		flag INTEGER,
		note TEXT
	)`, table)
	if _, err := db.Exec(statement); err != nil {
		return err
	}
	return db.Ping()
}

func countSQLiteRows(path, table string) (int64, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var count int64
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func countFileRows(path string) (int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	buffer := make([]byte, 64*1024)
	scanner.Buffer(buffer, 16<<20)
	var count int64
	for scanner.Scan() {
		if len(scanner.Bytes()) > 0 {
			count++
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, err
	}
	return count, nil
}
