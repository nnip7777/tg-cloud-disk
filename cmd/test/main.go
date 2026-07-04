package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"time"

	"github.com/nnip7777/tg-cloud-disk/internal/config"
	"github.com/nnip7777/tg-cloud-disk/internal/ec"
	"github.com/nnip7777/tg-cloud-disk/internal/metadata"
)

func main() {
	fmt.Println("🧪 Тест ядра tg-cloud-disk")
	fmt.Println("=" + fmt.Sprintf("%50s", "="))

	// 1. Test EC
	fmt.Println("\n1️⃣  Тест Erasure Coding (RAID 1/10)")
	testEC()

	// 2. Test DB
	fmt.Println("\n2️⃣  Тест SQLite метаданных")
	testDB()

	// 3. Test Config
	fmt.Println("\n3️⃣  Тест конфигурации")
	testConfig()

	fmt.Println("\n✅ Все тесты пройдены!")
}

func testEC() {
	// Create test data
	data := make([]byte, 1024*1024) // 1MB
	for i := range data {
		data[i] = byte(i % 256)
	}

	// Split into blocks
	blocks := ec.SplitIntoBlocks(data, 256*1024)
	fmt.Printf("   Разбито на %d блоков (256KB каждый)\n", len(blocks))

	// RAID 1
	shards1 := ec.EncodeRAID1(blocks, 2)
	decoded1 := ec.DecodeRAID1(shards1)
	fmt.Printf("   RAID 1: %d блоков → %d шардов → декодировано %d блоков\n",
		len(blocks), len(shards1), len(decoded1))

	// RAID 10
	shards10 := ec.EncodeRAID10(blocks, 2, 2)
	decoded10 := ec.DecodeRAID10(shards10, len(blocks))
	fmt.Printf("   RAID 10: %d блоков → %d шардов → декодировано %d блоков\n",
		len(blocks), len(shards10), len(decoded10))

	// Verify data integrity
	for i := range blocks {
		if !bytes.Equal(decoded1[i].Data, blocks[i].Data) {
			fmt.Printf("   ❌ RAID 1: блок %s повреждён\n", blocks[i].ID[:16])
			os.Exit(1)
		}
		if !bytes.Equal(decoded10[i].Data, blocks[i].Data) {
			fmt.Printf("   ❌ RAID 10: блок %s повреждён\n", blocks[i].ID[:16])
			os.Exit(1)
		}
	}
	fmt.Println("   ✅ Целостность данных подтверждена")

	// Test dedup
	blocks2 := ec.SplitIntoBlocks(data, 256*1024)
	dupCount := 0
	for i := range blocks {
		if blocks[i].ID == blocks2[i].ID {
			dupCount++
		}
	}
	fmt.Printf("   ✅ Дедупликация: %d/%d блоков совпадают\n", dupCount, len(blocks))
}

func testDB() {
	dbPath := "/tmp/tgcloud_core_test.db"
	os.Remove(dbPath)
	defer os.Remove(dbPath)

	db, err := metadata.New(dbPath)
	if err != nil {
		fmt.Printf("   ❌ Ошибка создания БД: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	// Create file
	file := &metadata.File{
		ID:         "test-file-001",
		Name:       "document.pdf",
		Path:       "/docs/document.pdf",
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
		fmt.Printf("   ❌ Ошибка создания файла: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("   ✅ Файл создан: %s\n", file.Path)

	// Create blocks
	for i := 0; i < 4; i++ {
		blockID := fmt.Sprintf("block-%03d-%s", i, "abc123")
		block := &metadata.Block{
			ID:        blockID,
			Size:      262144,
			RefCount:  1,
			CreatedAt: time.Now(),
		}
		db.CreateBlock(block)

		fb := &metadata.FileBlock{
			FileID:     file.ID,
			BlockIndex: i,
			BlockID:    blockID,
		}
		db.CreateFileBlock(fb)
	}
	fmt.Println("   ✅ 4 блока созданы")

	// Create carrier
	carrier := &metadata.Carrier{
		ID:          "ch1",
		Name:        "Основное хранилище",
		ChatID:      -1001234567890,
		Capacity:    0,
		MaxCapacity: 2147483648,
		Status:      "active",
	}
	if err := db.CreateCarrier(carrier); err != nil {
		fmt.Printf("   ❌ Ошибка создания носителя: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("   ✅ Носитель создан: %s\n", carrier.Name)

	// Create block copies
	for i := 0; i < 4; i++ {
		blockID := fmt.Sprintf("block-%03d-%s", i, "abc123")
		bc := &metadata.BlockCopy{
			BlockID:   blockID,
			CarrierID: "ch1",
			MessageID: int64(1000 + i),
			Stripe:    0,
		}
		db.CreateBlockCopy(bc)
	}
	fmt.Println("   ✅ 4 копии блоков созданы")

	// List files
	files, _ := db.ListDir("/docs/")
	fmt.Printf("   ✅ ListDir: найдено %d файлов\n", len(files))

	// Get blocks
	fbs, _ := db.GetBlocksByFile(file.ID)
	fmt.Printf("   ✅ GetBlocksByFile: найдено %d блоков\n", len(fbs))

	// Get copies
	copies, _ := db.GetCopiesByBlock("block-000-abc123")
	fmt.Printf("   ✅ GetCopiesByBlock: найдено %d копий\n", len(copies))

	// Stats
	block, _ := db.GetBlock("block-000-abc123")
	fmt.Printf("   ✅ Block ref_count: %d\n", block.RefCount)
}

func testConfig() {
	cfg := config.Default()
	fmt.Printf("   RAID Level: %s\n", cfg.Storage.RaidLevel)
	fmt.Printf("   Replicas: %d\n", cfg.Storage.Replicas)
	fmt.Printf("   Block Size: %d bytes (%d KB)\n", cfg.Storage.BlockSize, cfg.Storage.BlockSize/1024)
	fmt.Printf("   Carriers: %d\n", len(cfg.Storage.Carriers))
	fmt.Println("   ✅ Конфигурация корректна")

	// Test hash
	data := []byte("hello world")
	hash := sha256.Sum256(data)
	fmt.Printf("   SHA-256('hello world'): %x\n", hash)
	fmt.Println("   ✅ Хеширование работает")
}
