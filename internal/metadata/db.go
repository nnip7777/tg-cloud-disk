package metadata

import (
	"database/sql"
	"fmt"
	"log"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type DB struct {
	conn *sql.DB
}

type File struct {
	ID         string
	Name       string
	Path       string
	Size       int64
	MimeType   string
	CreatedAt  time.Time
	UpdatedAt  time.Time
	BlockCount int
	RaidLevel  string
	Replicas   int
	BlockSize  int
}

type Block struct {
	ID        string
	Size      int
	RefCount  int
	CreatedAt time.Time
}

type FileBlock struct {
	FileID     string
	BlockIndex int
	BlockID    string
}

type BlockCopy struct {
	BlockID   string
	CarrierID string
	MessageID int64
	Stripe    int
}

type Carrier struct {
	ID          string
	Name        string
	ChatID      int64
	FolderID    *int
	Capacity    int64
	MaxCapacity int64
	Status      string
	BlockSize   *int // override global block_size
}

type Snapshot struct {
	ID         string
	CarrierID  string
	Name       string
	CreatedAt  time.Time
	RefCounts  []byte // JSON с ref_counts на момент снимка
}

func New(dbPath string) (*DB, error) {
	conn, err := sql.Open("sqlite3", dbPath+"?_journal_mode=WAL")
	if err != nil {
		return nil, err
	}

	db := &DB{conn: conn}
	if err := db.migrate(); err != nil {
		return nil, err
	}

	return db, nil
}

func (db *DB) Close() error {
	return db.conn.Close()
}

func (db *DB) migrate() error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS files (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			path TEXT NOT NULL UNIQUE,
			size INTEGER NOT NULL,
			mime_type TEXT,
			created_at DATETIME,
			updated_at DATETIME,
			block_count INTEGER NOT NULL,
			raid_level TEXT NOT NULL DEFAULT 'raid1',
			replicas INTEGER NOT NULL,
			block_size INTEGER NOT NULL DEFAULT 262144
		)`,
		`CREATE TABLE IF NOT EXISTS blocks (
			id TEXT PRIMARY KEY,
			size INTEGER NOT NULL,
			ref_count INTEGER NOT NULL DEFAULT 1,
			created_at DATETIME
		)`,
		`CREATE TABLE IF NOT EXISTS file_blocks (
			file_id TEXT NOT NULL REFERENCES files(id),
			block_index INTEGER NOT NULL,
			block_id TEXT NOT NULL REFERENCES blocks(id),
			PRIMARY KEY (file_id, block_index)
		)`,
		`CREATE TABLE IF NOT EXISTS block_copies (
			block_id TEXT NOT NULL REFERENCES blocks(id),
			carrier_id TEXT NOT NULL,
			message_id INTEGER NOT NULL,
			stripe INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (block_id, carrier_id)
		)`,
		`CREATE TABLE IF NOT EXISTS carriers (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			chat_id INTEGER NOT NULL,
			folder_id INTEGER,
			capacity INTEGER NOT NULL DEFAULT 0,
			max_capacity INTEGER NOT NULL DEFAULT 0,
			status TEXT NOT NULL DEFAULT 'active',
			block_size INTEGER
		)`,
		`CREATE TABLE IF NOT EXISTS snapshots (
			id TEXT PRIMARY KEY,
			carrier_id TEXT NOT NULL REFERENCES carriers(id),
			name TEXT NOT NULL,
			created_at DATETIME,
			ref_counts BLOB NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_file_blocks_file ON file_blocks(file_id)`,
		`CREATE INDEX IF NOT EXISTS idx_file_blocks_block ON file_blocks(block_id)`,
		`CREATE INDEX IF NOT EXISTS idx_block_copies_block ON block_copies(block_id)`,
		`CREATE INDEX IF NOT EXISTS idx_block_copies_carrier ON block_copies(carrier_id)`,
		`CREATE INDEX IF NOT EXISTS idx_files_path ON files(path)`,
		`CREATE INDEX IF NOT EXISTS idx_blocks_ref ON blocks(ref_count)`,
	}

	for _, q := range queries {
		if _, err := db.conn.Exec(q); err != nil {
			return fmt.Errorf("migration failed: %w", err)
		}
	}

	return nil
}

func (db *DB) CreateFile(f *File) error {
	_, err := db.conn.Exec(
		`INSERT INTO files (id, name, path, size, mime_type, created_at, updated_at, block_count, raid_level, replicas, block_size)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.Name, f.Path, f.Size, f.MimeType, f.CreatedAt, f.UpdatedAt, f.BlockCount, f.RaidLevel, f.Replicas, f.BlockSize,
	)
	return err
}

func (db *DB) GetFileByPath(path string) (*File, error) {
	f := &File{}
	err := db.conn.QueryRow(
		`SELECT id, name, path, size, mime_type, created_at, updated_at, block_count, raid_level, replicas, block_size
		 FROM files WHERE path = ?`, path,
	).Scan(&f.ID, &f.Name, &f.Path, &f.Size, &f.MimeType, &f.CreatedAt, &f.UpdatedAt, &f.BlockCount, &f.RaidLevel, &f.Replicas, &f.BlockSize)
	if err != nil {
		return nil, err
	}
	return f, nil
}

func (db *DB) GetFileByID(id string) (*File, error) {
	f := &File{}
	err := db.conn.QueryRow(
		`SELECT id, name, path, size, mime_type, created_at, updated_at, block_count, raid_level, replicas, block_size
		 FROM files WHERE id = ?`, id,
	).Scan(&f.ID, &f.Name, &f.Path, &f.Size, &f.MimeType, &f.CreatedAt, &f.UpdatedAt, &f.BlockCount, &f.RaidLevel, &f.Replicas, &f.BlockSize)
	if err != nil {
		return nil, err
	}
	return f, nil
}

func (db *DB) DeleteFile(id string) error {
	_, err := db.conn.Exec(`DELETE FROM file_blocks WHERE file_id = ?`, id)
	if err != nil {
		return err
	}
	_, err = db.conn.Exec(`DELETE FROM files WHERE id = ?`, id)
	return err
}

func (db *DB) ListDir(dirPath string) ([]*File, error) {
	p1 := dirPath + "%"
	p2 := dirPath + "%/%"
	log.Printf("ListDir: dirPath=%q, p1=%q, p2=%q", dirPath, p1, p2)
	rows, err := db.conn.Query(
		`SELECT id, name, path, size, mime_type, created_at, updated_at, block_count, raid_level, replicas, block_size
		 FROM files WHERE path LIKE ? AND path NOT LIKE ?`,
		p1, p2,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var files []*File
	for rows.Next() {
		f := &File{}
		if err := rows.Scan(&f.ID, &f.Name, &f.Path, &f.Size, &f.MimeType, &f.CreatedAt, &f.UpdatedAt, &f.BlockCount, &f.RaidLevel, &f.Replicas, &f.BlockSize); err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, nil
}

func (db *DB) CreateBlock(b *Block) error {
	_, err := db.conn.Exec(
		`INSERT OR IGNORE INTO blocks (id, size, ref_count, created_at)
		 VALUES (?, ?, ?, ?)`,
		b.ID, b.Size, b.RefCount, b.CreatedAt,
	)
	return err
}

func (db *DB) GetBlock(id string) (*Block, error) {
	b := &Block{}
	err := db.conn.QueryRow(
		`SELECT id, size, ref_count, created_at FROM blocks WHERE id = ?`, id,
	).Scan(&b.ID, &b.Size, &b.RefCount, &b.CreatedAt)
	if err != nil {
		return nil, err
	}
	return b, nil
}

func (db *DB) IncrementBlockRefCount(id string) error {
	_, err := db.conn.Exec(`UPDATE blocks SET ref_count = ref_count + 1 WHERE id = ?`, id)
	return err
}

func (db *DB) DecrementBlockRefCount(id string) error {
	_, err := db.conn.Exec(`UPDATE blocks SET ref_count = ref_count - 1 WHERE id = ?`, id)
	return err
}

func (db *DB) DeleteBlock(id string) error {
	_, err := db.conn.Exec(`DELETE FROM block_copies WHERE block_id = ?`, id)
	if err != nil {
		return err
	}
	_, err = db.conn.Exec(`DELETE FROM blocks WHERE id = ?`, id)
	return err
}

func (db *DB) CreateFileBlock(fb *FileBlock) error {
	_, err := db.conn.Exec(
		`INSERT INTO file_blocks (file_id, block_index, block_id)
		 VALUES (?, ?, ?)`,
		fb.FileID, fb.BlockIndex, fb.BlockID,
	)
	return err
}

func (db *DB) GetBlocksByFile(fileID string) ([]*FileBlock, error) {
	rows, err := db.conn.Query(
		`SELECT file_id, block_index, block_id
		 FROM file_blocks WHERE file_id = ? ORDER BY block_index`, fileID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var fileBlocks []*FileBlock
	for rows.Next() {
		fb := &FileBlock{}
		if err := rows.Scan(&fb.FileID, &fb.BlockIndex, &fb.BlockID); err != nil {
			return nil, err
		}
		fileBlocks = append(fileBlocks, fb)
	}
	return fileBlocks, nil
}

func (db *DB) CreateBlockCopy(bc *BlockCopy) error {
	_, err := db.conn.Exec(
		`INSERT OR IGNORE INTO block_copies (block_id, carrier_id, message_id, stripe)
		 VALUES (?, ?, ?, ?)`,
		bc.BlockID, bc.CarrierID, bc.MessageID, bc.Stripe,
	)
	return err
}

func (db *DB) GetCopiesByBlock(blockID string) ([]*BlockCopy, error) {
	rows, err := db.conn.Query(
		`SELECT block_id, carrier_id, message_id, stripe
		 FROM block_copies WHERE block_id = ?`, blockID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var copies []*BlockCopy
	for rows.Next() {
		bc := &BlockCopy{}
		if err := rows.Scan(&bc.BlockID, &bc.CarrierID, &bc.MessageID, &bc.Stripe); err != nil {
			return nil, err
		}
		copies = append(copies, bc)
	}
	return copies, nil
}

func (db *DB) DeleteBlockCopies(blockID string) error {
	_, err := db.conn.Exec(`DELETE FROM block_copies WHERE block_id = ?`, blockID)
	return err
}

func (db *DB) CreateCarrier(c *Carrier) error {
	_, err := db.conn.Exec(
		`INSERT INTO carriers (id, name, chat_id, folder_id, capacity, max_capacity, status, block_size)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Name, c.ChatID, c.FolderID, c.Capacity, c.MaxCapacity, c.Status, c.BlockSize,
	)
	return err
}

func (db *DB) GetCarrier(id string) (*Carrier, error) {
	c := &Carrier{}
	err := db.conn.QueryRow(
		`SELECT id, name, chat_id, folder_id, capacity, max_capacity, status, block_size FROM carriers WHERE id = ?`, id,
	).Scan(&c.ID, &c.Name, &c.ChatID, &c.FolderID, &c.Capacity, &c.MaxCapacity, &c.Status, &c.BlockSize)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (db *DB) GetActiveCarriers() ([]*Carrier, error) {
	rows, err := db.conn.Query(`SELECT id, name, chat_id, folder_id, capacity, max_capacity, status, block_size FROM carriers WHERE status = 'active'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var carriers []*Carrier
	for rows.Next() {
		c := &Carrier{}
		if err := rows.Scan(&c.ID, &c.Name, &c.ChatID, &c.FolderID, &c.Capacity, &c.MaxCapacity, &c.Status, &c.BlockSize); err != nil {
			return nil, err
		}
		carriers = append(carriers, c)
	}
	return carriers, nil
}

func (db *DB) UpdateCarrierCapacity(id string, delta int64) error {
	_, err := db.conn.Exec(`UPDATE carriers SET capacity = capacity + ? WHERE id = ?`, delta, id)
	return err
}

func (db *DB) CreateSnapshot(s *Snapshot) error {
	_, err := db.conn.Exec(
		`INSERT INTO snapshots (id, carrier_id, name, created_at, ref_counts)
		 VALUES (?, ?, ?, ?, ?)`,
		s.ID, s.CarrierID, s.Name, s.CreatedAt, s.RefCounts,
	)
	return err
}

func (db *DB) GetSnapshot(id string) (*Snapshot, error) {
	s := &Snapshot{}
	err := db.conn.QueryRow(
		`SELECT id, carrier_id, name, created_at, ref_counts FROM snapshots WHERE id = ?`, id,
	).Scan(&s.ID, &s.CarrierID, &s.Name, &s.CreatedAt, &s.RefCounts)
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (db *DB) DeleteSnapshot(id string) error {
	_, err := db.conn.Exec(`DELETE FROM snapshots WHERE id = ?`, id)
	return err
}
