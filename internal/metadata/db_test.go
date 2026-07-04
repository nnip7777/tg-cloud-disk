package metadata

import (
	"os"
	"testing"
	"time"
)

func TestDB(t *testing.T) {
	dbPath := "/tmp/tgcloud_test.db"
	os.Remove(dbPath)
	defer os.Remove(dbPath)

	db, err := New(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Test CreateFile
	file := &File{
		ID:         "file-001",
		Name:       "test.pdf",
		Path:       "/docs/test.pdf",
		Size:       1024000,
		MimeType:   "application/pdf",
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
		BlockCount: 4,
		RaidLevel:  "raid1",
		Replicas:   2,
		BlockSize:  262144,
	}
	if err := db.CreateFile(file); err != nil {
		t.Fatal(err)
	}

	// Test GetFileByPath
	got, err := db.GetFileByPath("/docs/test.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != file.ID {
		t.Errorf("file ID mismatch: %s vs %s", got.ID, file.ID)
	}
	if got.Name != file.Name {
		t.Errorf("file name mismatch: %s vs %s", got.Name, file.Name)
	}

	// Test CreateBlock
	block := &Block{
		ID:        "abc123def456",
		Size:      262144,
		RefCount:  1,
		CreatedAt: time.Now(),
	}
	if err := db.CreateBlock(block); err != nil {
		t.Fatal(err)
	}

	// Test GetBlock
	gotBlock, err := db.GetBlock("abc123def456")
	if err != nil {
		t.Fatal(err)
	}
	if gotBlock.ID != block.ID {
		t.Errorf("block ID mismatch")
	}

	// Test IncrementBlockRefCount
	if err := db.IncrementBlockRefCount("abc123def456"); err != nil {
		t.Fatal(err)
	}
	gotBlock, _ = db.GetBlock("abc123def456")
	if gotBlock.RefCount != 2 {
		t.Errorf("ref_count should be 2, got %d", gotBlock.RefCount)
	}

	// Test CreateFileBlock
	fb := &FileBlock{
		FileID:     "file-001",
		BlockIndex: 0,
		BlockID:    "abc123def456",
	}
	if err := db.CreateFileBlock(fb); err != nil {
		t.Fatal(err)
	}

	// Test GetBlocksByFile
	fbs, err := db.GetBlocksByFile("file-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(fbs) != 1 {
		t.Errorf("expected 1 file_block, got %d", len(fbs))
	}

	// Test CreateCarrier
	carrier := &Carrier{
		ID:          "ch1",
		Name:        "Основное хранилище",
		ChatID:      -1001234567890,
		Capacity:    0,
		MaxCapacity: 2147483648,
		Status:      "active",
	}
	if err := db.CreateCarrier(carrier); err != nil {
		t.Fatal(err)
	}

	// Test GetActiveCarriers
	carriers, err := db.GetActiveCarriers()
	if err != nil {
		t.Fatal(err)
	}
	if len(carriers) != 1 {
		t.Errorf("expected 1 carrier, got %d", len(carriers))
	}

	// Test CreateBlockCopy
	bc := &BlockCopy{
		BlockID:   "abc123def456",
		CarrierID: "ch1",
		MessageID: 12345,
		Stripe:    0,
	}
	if err := db.CreateBlockCopy(bc); err != nil {
		t.Fatal(err)
	}

	// Test GetCopiesByBlock
	copies, err := db.GetCopiesByBlock("abc123def456")
	if err != nil {
		t.Fatal(err)
	}
	if len(copies) != 1 {
		t.Errorf("expected 1 copy, got %d", len(copies))
	}

	// Test ListDir - list files in /docs/ directory
	files, err := db.ListDir("/docs/")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Errorf("expected 1 file, got %d", len(files))
	}

	t.Log("All DB tests passed!")
}
